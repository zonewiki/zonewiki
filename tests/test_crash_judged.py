"""What the crash hunt promises, asks and accepts (tests/crash: ledger, oracles,
limits, the hunt's own counting), on small folders and repositories made by
hand: each oracle passes a whole one and fails a spoilt one, each limit is met at
its edge and not beyond it. No server, no strace: those run by ./run.sh crash."""

import hashlib
import json
import os
import random
import shutil
import subprocess
from collections import Counter
from dataclasses import replace
from functools import partial
from types import SimpleNamespace

import pytest

from tests.crash import __main__ as crash
from tests.crash import epoch, hands, hunt, limits, ops, oracles, plants, together
from tests.crash import ledger as ledgers
from tests.crash.epoch import pick, worst
from tests.crash.fsmodel import AGE, FILE, FOLDER, PROFILES, Inode, Log, earliest_commit, state, whole
from tests.crash.image import locks, snapshot
from tests.crash.ledger import COMMIT, DRAFT, PERSONS, PLACE, REMOVED, SAFE, VERSION, WRITTEN, Brought, GaveUp, Ledger, gave_up_in, given_up_in, look
from tests.crash.ops import refused, uncommitted
from tests.crash.putback import settings_put_back  # noqa: F401
from tests.crash.trace import HarnessError, HeldOut

P = "main/p.md"
STEPS = 12


def before(i):
    """The trace's length just before op i of judged_ledger's log."""
    return 2 * i - 1


def judged_ledger(*marks, base=("old",), times=None, written=None, came=None):
    """A ledger over a log of STEPS ops, a second apart or at times. A mark:
    (how, sent, answered, text of p.md or what it did, more). written: the ops
    that write a text to a file of main, each empty before: {op: (file, text)}.
    came: a commit of main's that lay there from the start."""
    log, written = Log(), written or {}
    git = log.there(0, "main", Inode(FOLDER, 0o755))
    files = {name: log.there(git, name, Inode(FILE, 0o644)) for name, _ in dict.fromkeys(written.values())}
    for name in (".git", "refs", "heads"):
        git = log.there(git, name, Inode(FOLDER, 0o755))
        if came and name == ".git":
            log.there(log.there(log.there(git, "objects", Inode(FOLDER, 0o755)), came[:2], Inode(FOLDER, 0o755)), came[2:], Inode(FILE, 0o444))
    n = log.there(0, "x", Inode(FILE, 0o644))
    for i in range(STEPS):
        t = times[i] if times else float(i)
        if i in SYNC_AT:
            log.sync((t, t, i, 2 * i, 2 * i + 1), git)
        elif i in written:
            log.write((t, t, i, 2 * i, 2 * i + 1), files[written[i][0]], 0, written[i][1].encode())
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
    assert wrong(ledger, 4, "") == wrong(ledger, 4, "by h") == []
    assert wrong(ledger, 5, None) == ["page gone"]      # an edit in place takes no name away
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
    assert [f.lost for f in oracles.o1(ledger, 5, task("closed", "closed"))] == ["task twice"]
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


def test_a_person_commits_what_git_can_add(repo):
    repo.save("kept", "there.md")
    repo.save("a", "staged.md")
    repo.save("a", "gone.md")
    repo.git("rm", "-q", "staged.md")       # a deletion stopped before its commit
    (repo.repo / "gone.md").unlink()
    (repo.repo / "new.md").write_text("n")
    e = ops.Epoch.__new__(ops.Epoch)
    e.wiki, e.open = repo.wiki, uncommitted(repo.wiki)
    assert e.open == ["main/gone.md", "main/new.md", "main/staged.md"] and e.to_commit() == ["main/gone.md", "main/new.md"]


def test_a_person_commits_no_file_that_lies_as_committed(repo):
    """git add ran for an edit, and the cut took the edit's file and not git's
    index: git status names the file, and git commit has nothing to commit."""
    repo.save("a", "p.md")
    repo.save("a", "out.md")
    repo.save("a", "other.md")
    for name in ("p.md", "other.md"):
        (repo.repo / name).write_text("b")
        repo.git("add", name)
    (repo.repo / "p.md").write_text("a")
    repo.git("rm", "-q", "--cached", "out.md")
    e = ops.Epoch.__new__(ops.Epoch)
    e.wiki, e.open = repo.wiki, sorted(set(uncommitted(repo.wiki)))
    assert e.open == ["main/other.md", "main/out.md", "main/p.md"] and e.to_commit() == ["main/other.md"]
    # Nor does one beside other writers.
    e.there = {("page", name): ["a"] for name in e.open}
    e.rng = SimpleNamespace(random=lambda: 0.0, choice=lambda its: its[-1])
    e.synced = e.own = False
    assert together._hand(e, "main/p", set()).more["file"] == "main/other.md"


def test_o6_an_answered_save_uncommitted_and_a_draft(repo):
    repo.save("old")
    (repo.repo / "p.md").write_text("new")
    assert uncommitted(repo.wiki) == [P]

    def asked(k, how=VERSION, notes=None, killed=False):
        found = oracles.o6(judged_ledger((how, 1, 3, "new")), k, repo.wiki, "main", notes or {}, look(repo.wiki), oracles.history(repo.repo).objects, killed)
        return [f.lost for f in found]

    assert asked(3) == asked(3, killed=True) == ["page uncommitted"]
    assert asked(2) == asked(3, DRAFT) == asked(3, SAFE) == asked(3, WRITTEN) == []
    st = (repo.repo / "p.md").stat()
    named = {"p.md": [[1, 1], [st.st_mtime_ns, st.st_size], None]}
    assert asked(2, notes=named) == ["noted file uncommitted"] and asked(2, notes=named, killed=True) == []
    assert asked(3, DRAFT, notes=named) == ["noted file uncommitted"] and asked(3, WRITTEN, notes=named) == []
    assert asked(2, notes={"p.md": [[st.st_mtime_ns + 1, st.st_size]]}) == []
    (repo.repo / "p.md").unlink()
    assert asked(2, notes=named) == ["noted file uncommitted"] and asked(2, notes={"p.md": [None, [1, 1]]}) == []
    repo.save("new")
    assert asked(3) == []
    # A person's newer version, and the page as it was saved before it.
    repo.save("newer")
    (repo.repo / "p.md").write_text("new")
    assert uncommitted(repo.wiki) == [P] and asked(3) == []


def test_a_lost_deletion_is_excused_only_where_git_may_have_a_persons_newer_page(repo):
    repo.save("old")
    (repo.repo / "p.md").unlink()
    objects = oracles.history(repo.repo).objects
    gone, wrote = (VERSION, 1, 2, None), (SAFE, 3, 4, "mine")

    def ask(*marks):
        ledger = judged_ledger(gone, *marks)
        handed = ledger.hand_on(9, look(repo.wiki), False, {}, {}).made.get(("page", P))
        return [f.lost for f in oracles.o6(ledger, 9, repo.wiki, "main", {}, look(repo.wiki), objects)], handed

    commit = lambda space: (PERSONS, 5, 6, [], {"sha": SHA, "space": space})
    assert ask(wrote, commit("main")) == ([], None)
    lost = (["page uncommitted"], (VERSION, VERSION))
    assert ask() == ask(commit("main")) == ask(wrote, commit("dev")) == ask(wrote) == lost
    assert ask((SAFE, 3, 4, [["page", "main/q.md", "mine"]]), commit("main")) == lost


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


def test_o6_a_task_file_of_an_epoch_before_may_wait_where_the_history_was_left(repo):
    """As a page of then: its entry may be the first start's, which the cut fell into."""
    (repo.repo / "_tasks").mkdir()
    repo.save("[]", "_tasks/tasks.json")
    (repo.repo / "_tasks/tasks.json").write_text("[ ]")
    asked = lambda left, k=9: [f.lost for f in oracles.o6(judged_ledger(("", 1, 2, [], {"name": "start"}), times=[5.0] * STEPS), k, repo.wiki, "main", {}, look(repo.wiki), set(), left=left)]
    assert asked(4.9) == asked(4.9, 1) == []                            # the run began, or was still to begin, after that moment
    assert asked(5.0) == asked(None) == ["task file uncommitted"]       # an older run had the time; the history wasn't left


def test_o6_a_tasks_own_file_is_owed_once_its_upload_was_answered(repo):
    """No start commits one a kill left: it is no task file (tasks.md)."""
    repo.save("old")
    file = repo.repo / "_tasks/files/t/_assets/x.bin"
    file.parent.mkdir(parents=True)
    file.write_text("abc")
    name = "main/_tasks/files/t/_assets/x.bin"
    did = [["upload", name, look(repo.wiki)["upload", name][0]]]
    assert [f.lost for f in oracles.o6(judged_ledger((VERSION, 1, 2, did)), 9, repo.wiki, "main", {}, look(repo.wiki), set())] == ["upload uncommitted"]
    assert not oracles.o6(judged_ledger((VERSION, 1, None, did)), 9, repo.wiki, "main", {}, look(repo.wiki), set(), killed=True)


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
    assert [f.lost for f in oracles.o7_log(tmp_path, "x\npanic: no\n")] == ["panic", "a record left open: the log doesn't say"]


def test_what_was_wrong_before_any_cut_is_a_finding():
    marks = [{"name": "save", "run": 1}, {"name": "upload", "run": 2, "wrong": "answered 500"}]
    assert [(f.oracle, f.op) for f in oracles.live(marks)] == [("live", "upload")]


def test_each_kind_of_wrong_before_any_cut_is_a_key_of_its_own():
    wrongs = {"save got no answer: TimeoutError: 120 s": "no answer TimeoutError", "save was answered 500: no 403": "answered 500",
              "save was refused (403), though nobody was beside it: no": "refused 403",
              "no order of save by tester (answered), save by bob (answered) leaves what is there: page main/p.md held 'a' and holds 'b'": "no order of several writers",
              "the start left a stopped move half done: [('page in both spaces', 'main/a.md and dev/a.md')]": "a stopped move half done page in both spaces",
              "save was answered 302, and page main/p.md held 'a' and holds 'b', not 'c'": "left something else",
              "save was answered 302, and page main/q.md held 'a' and holds 'b', which it had no part in": "changed what it had no part in",
              "save was answered 302, and page main/p.md doesn't hold 'c'": "answered, not done",
              "the server exited with -11 when stopped": "exited with -11", "after save: git status in main ended with 128: x": "git can't read what it left",
              "the server didn't start": "no start", "something new": "else",
              "save by bob was answered 500: x; save by carol was refused (403), though nobody else": "answered 500 and refused 403"}
    marks = [{"name": "save", "run": 1, "wrong": wrong} for wrong in wrongs]
    assert [f.lost.removeprefix("wrong before any cut: ") for f in oracles.live(marks)] == list(wrongs.values())


class Refusal:
    status_code, headers = 403, {}

    def get_data(self, as_text):
        return "no"


@pytest.mark.parametrize("name, wrong", [("save", True), ("change task", True), ("ask to move task", False)])
def test_a_refusal_with_nobody_beside_it_is_wrong_but_for_a_question(name, wrong):
    e = ops.Epoch.__new__(ops.Epoch)
    e.there = {("page", P): ["old"]}
    said = e._wrong(name, Refusal(), None, [], {("page", P): {"new"}}, False)
    assert (f"{name} was refused (403), though nobody was beside it: no" == said) if wrong else said == ""
    assert "which it had no part in" in e._wrong(name, Refusal(), None, [["page", P, "new"]], {}, False)


# The limits, at the edge and beyond.

def test_design_last_half_minute():
    assert limits.last_half_minute([1, AGE], True)
    assert not limits.last_half_minute([1, AGE + 0.1], True) and not limits.last_half_minute([1], False)


SHA, OTHER = "ab" * 20, "cd" * 20
LOST = f"the lost commit {SHA} isn't Zonewiki's, or not known to be"
TORN = "the branch's file is torn, and no line of a saved note can be read"


def persons_commit_met(reason=LOST, o1=True, later=AGE, k=5, answered=3, space="main", torn=((SHA, 0),), more=(), note=(), logged=b"", **mark):
    times = [0.0] * 2 + [later] * (STEPS - 2)
    ledger = judged_ledger((PERSONS, 1, answered, [], {"sha": SHA, "synced": False, **mark}), *more, times=times, came=FROM)       # the save under theirs
    return limits.persons_commit(reason, space, ledger, k, list(torn), [*torn, (FROM, 0)], limits.Told(list(note), logged), o1) == SHA


@pytest.mark.parametrize("reason", [LOST, TORN])
def test_design_persons_commit_lost(reason):
    """With neither a note nor a branch's log in the image."""
    def met(**how):
        return persons_commit_met(reason, **how)

    assert met() and met(synced=True, answered=6)
    assert not met(synced=True) and not met(o1=False) and not met(later=AGE + 0.1) and not met(sha=OTHER) and not met(k=1)
    assert not met(torn=())                                     # it is whole: something else is wrong
    assert not met(space="dev")
    assert not met(note=[{"at": 1, "head": FROM}]) and not met(logged=FULL) and not met(logged=FULL.splitlines(True)[0]) and not met(logged=b"\0")     # the start had a way back
    for other in ("the branch wasn't written by the last save", "", f"the branch's log ends at {SHA}, which isn't Zonewiki's", f"{LOST}, and more", LOST.replace(SHA, OTHER),
                  ON_SAVED, f"someone else's commit {SHA} is newer than the last save", f"the commit {SHA} is lost in new words"):
        assert not persons_commit_met(other)


def test_a_persons_lost_commit_that_no_git_commit_brought_is_the_limits():
    def met(words, reason=LOST, end="\n", **how):
        logged = FULL.splitlines(True)[0] + f"{FROM} {SHA} hand <h> 2 +0000\t{words}{end}".encode()
        return persons_commit_met(reason, logged=logged, note=[{"made": FROM, "parent": ""}], **how)

    assert met("pull: Fast-forward") and met("merge x: Fast-forward") and met("reset: moving to x")
    assert not met("commit: by hand") and not met("commit (amend): by hand") and not met("commit: reset: x") and not met("")
    assert not met("pull: Fast-forward", end="") and not met("pull: Fast-forward", reason=TORN) and not met("pull: Fast-forward", o1=False)
    assert not met("pull: Fast-forward", torn=()) and not met("pull: Fast-forward", synced=True)


def test_a_commit_was_made_before_the_cut_by_the_recording():
    log = Log()
    at = 0
    for name in ("main", ".git", "objects", SHA[:2]):
        at = log.there(at, name, Inode(FOLDER, 0o755))
    ledger = judged_ledger()
    log.there(at, SHA[2:], Inode(FILE, 0o444))
    assert not limits._made(ledger, 3, "main", SHA)
    ledger.log = log
    assert limits._made(ledger, 0, "main", SHA) and not limits._made(ledger, 0, "main", OTHER) and not limits._made(ledger, 0, "dev", SHA)


def test_a_lost_commit_the_log_doesnt_name_is_a_persons_only_where_all_that_are_lost_are(monkeypatch):
    mine = [(PERSONS, 2, 3, [], {"sha": OTHER, "synced": False})]
    assert not persons_commit_met(TORN, torn=((SHA, 0), (OTHER, 0))) and not persons_commit_met(TORN, torn=((OTHER, 1), (SHA, 0)))     # one of Zonewiki's, that had a note
    assert persons_commit_met(TORN, torn=((SHA, 0), (OTHER, 0)), more=mine)
    assert persons_commit_met(TORN, torn=((OTHER, AGE), (SHA, 0)))           # made after the cut, in its second
    monkeypatch.setattr(limits, "_made", lambda ledger, k, space, sha: sha in (OTHER, FROM))
    assert not persons_commit_met(TORN, torn=((OTHER, AGE), (SHA, 0)))       # or before it
    assert persons_commit_met(torn=((SHA, 0), (OTHER, 0)))                      # named: the other is asked for by itself


FROM = "ef" * 20
FULL = f"{'0' * 40} {FROM} Zonewiki <z> 1 +0000\tcommit: a\n{FROM} {SHA} Zonewiki <z> 2 +0000\tcommit: b\n".encode()
CLOSED = {4: ("q.md", '{"made":"%s","parent":"%s"}' % (OTHER, SHA))}     # the line that closes a save on SHA, as the recording has it


ON_SAVED = f"someone else's commit {SHA} stands on the last save's or beside it"
SAVED = [{"at": 1, "head": "", "files": {}}, {"made": FROM, "parent": ""}]


BESIDE = f"someone else's commit {SHA} is newer than what is lost, and isn't on the way back"
UNDER = FULL.splitlines(True)[0]        # what a cut leaves of the branch's log that takes the person's line


def test_design_persons_whole_commit_on_the_last_save(monkeypatch):
    def met(reason=ON_SAVED, head="", torn=(), line=((SHA, 1), (FROM, 0)), note=SAVED, logged=UNDER, o1=True, later=2.0, made=False, answered=3, space="main", more=(), written=CLOSED, **mark):
        monkeypatch.setattr(limits, "_made", lambda ledger, k, space, sha: made)
        ledger = judged_ledger((PERSONS, 1, answered, [], {"sha": SHA, "synced": False, **mark}), *more, times=[0.0] * 2 + [later] * (STEPS - 2), written=written)
        return limits.persons_on_save(reason, space, ledger, 5, head, list(torn), [list(its) for its in line], limits.Told(list(note), logged), o1)     # lists: a kept finding's are read from JSON

    later_one = ((OTHER, 9), (SHA, 1), (FROM, 0))
    assert met() and met(note=SAVED[:1]) and met(answered=None) and met(synced=True)    # the save's line closed; open; the cut fell into the commit; it is whole either way
    assert met(torn=((OTHER, 9),), line=later_one)                      # one made after the cut
    assert not met(torn=((SHA, 1),)) and not met(line=later_one)        # theirs isn't whole, or not the newest
    assert not met(later=AGE + 0.1) and not met(space="dev") and not met(sha=OTHER) and not met(o1=False)
    assert not met(head=FROM)                                           # the branch's file isn't torn
    assert not met(note=[]) and not met(note=[{"made": OTHER, "parent": FROM}])                     # another save is the last
    assert not met(logged=FULL) and not met(logged=UNDER[:-1]) and not met(logged=b"") and not met(logged=FULL[:-5])      # a line, or a part of one, shows theirs; none shows the save
    assert not met(more=((PERSONS, 0, 1, [], {"sha": FROM, "synced": True}),))                      # it stands on a person's
    assert not met(reason=ON_SAVED.replace(SHA, OTHER)) and not met(reason=LOST) and not met(reason=BESIDE)
    assert not met(reason=f"someone else's commit {SHA} stands on something new")

    def lost(torn=((OTHER, 1),), line=((OTHER, 1), *later_one[1:]), note=(*SAVED, {"at": 2, "head": FROM}), **how):
        return met(torn=torn, line=line, note=note, **how)

    third = ("12" * 20, 1)
    assert lost() and lost(torn=((OTHER, 9),), line=later_one, made=True)                 # with it the one save on it, whose line was open
    assert not lost(note=SAVED) and not lost(note=(*SAVED, {"at": 2, "head": SHA})) and not lost(note=(*SAVED, {"made": OTHER, "parent": SHA}))
    assert not lost(written={})                                         # it was never closed
    assert not lost(more=((PERSONS, 2, 3, [], {"sha": OTHER, "synced": False}),))         # it is a person's
    assert not lost(torn=(third, (OTHER, 1)), line=(third, (OTHER, 1), *later_one[1:]))   # two are lost


def test_design_persons_whole_commit_with_no_note(monkeypatch):
    """SHA is the person's, on Zonewiki's FROM, whose line the branch's log ends
    with (UNDER); HEAD's log ends with the person's."""
    def met(reason=BESIDE, head="", torn=(), line=((SHA, 1), (FROM, 0)), note=(), logged=UNDER, heads=FULL, o1=True, later=2.0, made=False, space="main", more=(), **mark):
        monkeypatch.setattr(limits, "_made", lambda ledger, k, space, sha: made or sha == FROM)     # FROM came with the base
        ledger = judged_ledger((PERSONS, 1, 3, [], {"sha": SHA, "synced": False, **mark}), *more, times=[0.0] * 2 + [later] * (STEPS - 2))
        return limits.persons_on_save(reason, space, ledger, 5, head, list(torn), [list(its) for its in line], limits.Told(list(note), logged, heads), o1)

    later_one = ((OTHER, 9), (SHA, 1), (FROM, 0))
    assert met() and met(reason=f"someone else's commit {SHA} stood on the branch, or beside it, and isn't on the way back")
    assert met(torn=((OTHER, 9),), line=later_one)                      # one made after the cut
    assert not met(torn=((OTHER, 1),), line=((OTHER, 1), *later_one[1:])) and not met(torn=((OTHER, 9),), line=later_one, made=True)     # one lost
    assert not met(torn=((SHA, 1),)) and not met(torn=((SHA, 1), (FROM, 0))) and not met(line=())      # theirs isn't whole; no history is known
    assert not met(line=later_one) and not met(line=((SHA, 1),))        # it isn't the newest; it stands on nothing
    assert not met(later=AGE + 0.1) and not met(space="dev") and not met(sha=OTHER) and not met(o1=False)
    assert not met(head=FROM) and not met(head=SHA)                     # the branch's file isn't torn
    assert not met(note=SAVED) and not met(note=[{"at": 1, "head": FROM}])      # a note is there
    assert not met(heads=UNDER) and not met(heads=b"") and not met(heads=FULL[:-1])                # HEAD's log hasn't their whole line at its end
    assert not met(logged=FULL) and not met(logged=b"") and not met(logged=UNDER[:-1]) and not met(logged=UNDER.replace(FROM.encode(), OTHER.encode()))
    assert not met(heads=FULL.replace(f"{FROM} {SHA} ".encode(), f"{OTHER} {SHA} ".encode()))      # their line isn't from that commit
    assert not met(more=((PERSONS, 0, 1, [], {"sha": FROM, "synced": True}),))                     # it stands on a person's
    assert not met(reason=LOST) and not met(reason=TORN) and not met(reason=ON_SAVED)


MADE, OPENED = {"made": FROM, "parent": OTHER}, {"at": 1, "head": OTHER, "files": {}}


@pytest.mark.parametrize("why, base, steps, met", [
    ("the commit came with the base", ["commit"], [], True),
    ("the save's note was never written", [], ["commit"], False),
    ("the cut took the note", [], ["note", OPENED, "commit", MADE], False),
    ("the cut took the end of a note renamed", [], ["note", OPENED, "commit", MADE, "rename"], False),
    ("the cut took a later save's note", ["commit"], ["note", {"at": 2, "head": SHA}], False),
    ("a start dropped the note", [], ["note", OPENED, "commit", MADE, "drop"], True),
    ("a start dropped it, not closed", [], ["note", OPENED, "commit", "drop"], True),
    ("a start dropped it, renamed", [], ["note", OPENED, "commit", MADE, "rename", "drop old"], True),
    ("it was dropped before the commit", [], ["note", OPENED, "drop", "commit"], False),
    ("the note dropped is another save's", [], ["note", {"made": OTHER, "parent": "x"}, "commit", "drop"], False),
    ("the note dropped is open on another commit", [], ["note", {"at": 1, "head": "x"}, "commit", "drop"], False),
    ("the note dropped is another space's", [], ["dev note", OPENED, "commit", MADE, "dev drop"], False),
    ("a start dropped a later save's note, over the base", ["commit"], ["note", {"at": 2, "head": FROM}, "drop"], False),
    ("a start dropped a later save's note", [], ["note", OPENED, "commit", MADE, "drop", "note", {"at": 2, "head": FROM}, "drop"], False),
    ("a later save has neither note nor commit, over the base", ["commit"], ["ask", "answer"], False),
    ("a later save has neither note nor commit", [], ["note", OPENED, "commit", MADE, "drop", "ask", "answer"], False),
    ("a later task's save has neither", ["commit"], ["ask task", "answer"], False),
    ("a later save of a deleted task has neither", ["commit"], ["ask gone", "answer"], False),
    ("a later save has neither, and wasn't answered", ["commit"], ["ask"], True),
    ("a later save of another space has neither", ["commit"], ["ask dev", "answer"], True),
    ("a later task's save of another space has neither", ["commit"], ["ask dev task", "answer"], True),
    ("the save that made it was answered", [], ["ask", "note", OPENED, "commit", MADE, "answer", "drop"], True),
])
def test_a_missing_note_is_accepted_only_where_the_recording_says_why(why, base, steps, met):
    """FROM is Zonewiki's, SHA the person's on it, made after steps, whole or
    lost; the image has no note."""
    log, asks = Log(), {"ask": ["page", P, "new"], "ask dev": ["page", "dev/p.md", "new"], "ask gone": ["task", "t", None],
                        "ask task": ["task", "t", json.dumps(["t", "", False, "todo"])], "ask dev task": ["task", "t", json.dumps(["t", "", False, "dev/todo"])]}
    gits = {space: log.there(log.there(0, space, Inode(FOLDER, 0o755)), ".git", Inode(FOLDER, 0o755)) for space in ("main", "dev")}
    objects = log.there(log.there(gits["main"], "objects", Inode(FOLDER, 0o755)), FROM[:2], Inode(FOLDER, 0o755))
    x, at, size = log.there(0, "x", Inode(FILE, 0o644)), 0, 0
    if base:
        log.there(objects, FROM[2:], Inode(FILE, 0o444))
    for i, step in enumerate([*steps, *["x"] * (STEPS - len(steps))]):
        when, git = (float(i), float(i), i, 2 * i, 2 * i + 1), gits["dev" if str(step).startswith("dev") else "main"]
        if isinstance(step, dict):
            text = json.dumps(step).encode() + b"\n"
            log.write(when, at, size, text)
            size += len(text)
        elif step in ("x", "answer", *asks):
            log.write(when, x, 0, b"x")
        elif step == "commit":
            log.make(when, objects, FROM[2:], FILE, 0o444)
        elif step == "rename":
            log.rename(when, git, "zonewiki-saved", git, "zonewiki-saved.old")
        elif step.endswith("note"):
            at, size = log.make(when, git, "zonewiki-saved", FILE, 0o600), 0
        else:
            log.remove(when, git, "zonewiki-saved.old" if step.endswith("old") else "zonewiki-saved")
    marks = [{"name": "save", "how": VERSION, "run": 1, "begun": before(i), "ended": before(steps.index("answer") + 1) if "answer" in steps else None, "did": [asks[step]], "open": []}
             for i, step in enumerate(steps) if str(step) in asks]
    marks.append({"name": PERSONS, "how": PERSONS, "run": 1, "begun": before(8), "ended": before(9), "did": [], "open": [], "sha": SHA, "synced": False})
    ledger, line = Ledger({}, marks, log), [[SHA, 8], [FROM, 3], [OTHER, 0]]
    assert limits.persons_on_save(BESIDE, "main", ledger, 11, "", [], line, limits.Told([], UNDER, FULL), True) == met, why
    assert limits.persons_commit(TORN, "main", ledger, 11, line[:1], line, limits.Told(), True) == (SHA if met else ""), why


def test_a_persons_lost_commit_on_their_whole_one_asks_for_the_save_under_both():
    mine = [(PERSONS, 0, 1, [], {"sha": OTHER, "synced": True})]

    def met(line):
        ledger = judged_ledger(*mine, (PERSONS, 1, 3, [], {"sha": SHA, "synced": False}))
        asked = []
        with pytest.MonkeyPatch.context() as patch:
            patch.setattr(limits, "_needs_no_note", lambda ledger, k, space, sha, parent: asked.append((sha, parent)) or True)
            return limits.persons_commit(TORN, "main", ledger, 5, [(SHA, 2)], line, limits.Told(), True), asked

    assert met([(SHA, 2), (OTHER, 1), (FROM, 0), (THIRD, 0)]) == (SHA, [(FROM, THIRD)])
    assert met([(SHA, 2), (FROM, 0)]) == (SHA, [(FROM, "")])
    assert met([(SHA, 2), (OTHER, 1)]) == met([(SHA, 2)]) == ("", [])       # no save is known under it


def test_a_persons_whole_commit_with_no_note_is_counted_where_the_cut_tore_the_branch(repo, judged, monkeypatch):
    save, sha = repo.git("rev-parse", "HEAD"), repo.save("theirs", name="r.md", at=1_700_000_010)
    judged.lines.update(oracles.lines_of(repo.wiki))
    said = LEFT_LOST.replace("the lost commit {sha} isn't Zonewiki's, or not known to be", BESIDE.replace(SHA, sha))
    mine = ((SAFE, 9, 10, [["page", "main/r.md", "theirs"]], {"open": ["main/r.md"]}), (PERSONS, 10, None, [], {"sha": sha, "synced": False}))
    verdict, found = judged(log=said, more=mine)
    assert found and not verdict.met[limits.ON_SAVE]                    # the branch is whole
    log = repo.repo / ".git/logs/refs/heads/main"

    def tear():
        (repo.repo / ".git/refs/heads/main").write_text("")
        log.write_bytes(b"".join(log.read_bytes().splitlines(True)[:-1]))

    verdict, found = judged(tear, said, more=mine)
    assert found and not verdict.met[limits.ON_SAVE]                    # the recording doesn't say why the save has no note
    monkeypatch.setattr(limits, "_needs_no_note", lambda ledger, k, space, its, parent: its == save)
    verdict, found = judged(log=said, more=mine)
    assert found == [] and verdict.met[limits.ON_SAVE] == 1
    verdict, found = judged(lambda: (repo.repo / ".git/logs/HEAD").write_bytes(log.read_bytes()), said, more=mine)
    assert found and not verdict.met[limits.ON_SAVE]                    # no log names theirs


def test_a_persons_whole_commit_on_the_last_save_is_counted_where_the_cut_tore_the_branch(repo, judged, monkeypatch):
    save, sha = repo.git("rev-parse", "HEAD"), repo.save("theirs", name="r.md", at=1_700_000_010)
    (repo.repo / ".git/zonewiki-saved").write_text(f'{{"made":"{save}","parent":"{judged.sha}"}}\n')
    judged.lines.update(oracles.lines_of(repo.wiki))
    said = LEFT_LOST.replace("the lost commit {sha} isn't Zonewiki's, or not known to be", f"someone else's commit {sha} stands on the last save's or beside it")
    mine = ((SAFE, 9, 10, [["page", "main/r.md", "theirs"]], {"open": ["main/r.md"]}), (PERSONS, 10, None, [], {"sha": sha, "synced": False}))
    verdict, found = judged(log=said, more=mine)
    assert found and not verdict.met[limits.ON_SAVE]                    # the branch is whole: nothing to leave
    verdict, found = judged(lambda: (repo.repo / ".git/refs/heads/main").write_text(""), said, more=mine)
    assert found and not verdict.met[limits.ON_SAVE]                    # their line shows it is the branch's
    log = repo.repo / ".git/logs/refs/heads/main"
    verdict, found = judged(lambda: log.write_bytes(b"".join(log.read_bytes().splitlines(True)[:-1])), said, more=mine)
    assert found == [] and verdict.met[limits.ON_SAVE] == 1


def test_design_edit_in_saves_commit(monkeypatch):
    """The save's file is q.md of main; its commit is SHA, on FROM."""
    opened, closed = {"at": 1, "head": FROM, "files": {"q.md": [7, 3]}}, {"made": SHA, "parent": FROM}

    def met(note=(opened, closed), lies=(7, 3), line=(SHA, FROM), held="the edit", edit=(3, 4), did="the edit", name="main/q.md", how=SAFE,
            k=9, written=None, made=3, answered=5):
        monkeypatch.setattr(limits, "_made", lambda ledger, k, space, sha: (space, sha) == ("main", SHA) and k > made)
        written = {4: ("q.md", held or "")} if written is None else written
        ledger = judged_ledger((VERSION, 2, answered, [["page", "main/q.md", "saved"]]), (how, *edit, [["page", name, did]]), written=written)
        text_in = lambda sha, file: ledgers.blob(held) if held is not None and (sha, file) == (SHA, "q.md") else ""
        return limits.edit_in_save("main/q.md", list(lies), text_in, ledger, k, 0, limits.Told(list(note)), set(line))

    assert met() and met(how=PLACE) and met(edit=(1, 3)) and met(edit=(4, None))
    assert met(note=({"at": 0, "files": {"q.md": [1, 1]}}, opened, closed, {"at": 2, "head": SHA, "files": {"p.md": None}}))
    assert not met(note=()) and not met(lies=(8, 3)) and not met(lies=(7, 4))
    assert not met(note=(opened, closed, {"at": 2, "head": SHA, "files": {"q.md": [9, 3]}}, {"made": OTHER, "parent": SHA}))     # a later line names it otherwise
    assert not met(note=(opened,)) and not met(note=(opened, {"at": 2, "head": FROM, "files": {}}, closed))                      # the line is open
    assert not met(note=(opened, {"made": None})) and not met(note=(opened, {**closed, "parent": OTHER}))
    assert not met(line=(FROM,))                                            # its commit isn't in the history
    assert not met(held="saved") and not met(held="else") and not met(held=None)        # what it holds is no edit's, or can't be read
    assert not met(edit=(0, 2)) and not met(edit=(5, 6))                    # before the save, or after it
    assert not met(name="main/p.md") and not met(how=VERSION) and not met(did=None, held="")
    # Just before the cut the page held the edit, or the cut didn't take it.
    save, edit = ("q.md", "the save"), ("q.md", "the edit")
    assert met(written={3: save, 4: edit}) and met(k=5) and not met(k=4)
    assert not met(made=1) and not met(made=5) and not met(answered=None) and met(answered=8, k=5) and not met(answered=8, made=5, k=5)     # another change's commit
    assert not met(written={3: edit, 4: save}) and not met(written={4: save}) and not met(written={})


def test_a_page_whose_saves_commit_holds_an_edit_is_counted_once_all_is_read(repo, monkeypatch):
    monkeypatch.setattr(limits, "_made", lambda ledger, k, space, its: k > 1)
    under = repo.save("old")
    sha = repo.save("by hand")
    (repo.repo / "p.md").write_text("by zone")
    st = (repo.repo / "p.md").stat()
    told = limits.Told([{"at": 1, "head": under, "files": {"p.md": [st.st_mtime_ns, st.st_size]}}, {"made": sha, "parent": under}])
    save, edit = ("p.md", "by zone"), ("p.md", "by hand")

    def asked(line=(sha, under), written={1: save, 2: edit}, **more):
        ledger, met = judged_ledger((SAFE, 1, 2, "by hand"), (VERSION, 1, 3, "by zone"), written=written), Counter()
        found = oracles.o6(ledger, 9, repo.wiki, "main", {}, look(repo.wiki), oracles.history(repo.repo).objects, line=set(line), met=met, **more)
        return [f.lost for f in found], met[limits.EDIT_IN_SAVE]

    assert asked(told=told) == ([], 1)
    assert asked() == asked(told=limits.Told()) == asked(told=told, line=[under]) == (["page uncommitted"], 0)
    # The server committed another text than it wrote, and the cut took nothing; a kill never does.
    assert asked(told=told, written={1: edit, 2: save}) == asked(told=told, killed=True) == (["page uncommitted"], 0)


def test_a_noted_file_whose_commit_holds_an_edit_is_counted(repo, monkeypatch):
    """The text that lies came with the base: a save commits it before its own
    write, which it then refuses; a person's edit in between is what it took."""
    under, sha = repo.save("old"), repo.save("by hand")
    (repo.repo / "p.md").write_text("as it came")
    st = (repo.repo / "p.md").stat()
    its = [st.st_mtime_ns, st.st_size]
    told = limits.Told([{"at": 1, "head": under, "files": {"p.md": its}}, {"made": sha, "parent": under}])
    monkeypatch.setattr(limits, "_made", lambda ledger, k, space, its: k > made)
    made, edit, save = 2, (SAFE, 1, 2, "by hand"), (VERSION, 1, 3, [])

    def asked(*marks, written={2: ("p.md", "by hand")}, **more):
        met = Counter()
        ledger = judged_ledger(*marks, base=("as it came",), written=written)
        found = oracles.o6(ledger, 9, repo.wiki, "main", {"p.md": [its]}, look(repo.wiki), oracles.history(repo.repo).objects, line={sha, under},
                           **{"met": met, "told": told, **more})
        return [f.lost for f in found], met[limits.EDIT_IN_SAVE]

    noted = ["noted file uncommitted"], 0
    assert asked(edit, save) == ([], 1)
    assert asked(save) == asked(edit) == asked(edit, (VERSION, 1, None, [])) == asked(edit, (DRAFT, 1, 3, [])) == noted     # no edit, no save that ended
    assert asked(edit, save, written={}) == asked(edit, save, told=None) == noted                                          # the cut took nothing
    assert asked(edit, save, killed=True) == ([], 0)            # as before: a noted file isn't asked for after a kill
    made = 5
    assert asked(edit, save) == noted                           # another change's commit


def refused_under(puts=("the save", "the edit"), save=(0, 7), edit=(3, 6), how=SAFE, group=2, times=None, synced=None, **its):
    """A person's edit beside a save that was refused. puts: the texts renamed
    onto p.md, which held old; three ops each (0 to 2, 3 to 5). synced: the op
    that syncs the folder."""
    log = Log()
    main = log.there(0, "main", Inode(FOLDER, 0o755))
    log.there(main, "p.md", Inode(FILE, 0o644, b"old"))
    x = log.there(0, "x", Inode(FILE, 0o644))

    def when():
        n = len(log.ops)
        t = times[n] if times else float(n)
        return t, t, n, 2 * n, 2 * n + 1

    for text in puts:
        n = log.make(when(), main, ".tmp", FILE, 0o644)
        log.write(when(), n, 0, text.encode())
        log.rename(when(), main, ".tmp", main, "p.md")
    while len(log.ops) < STEPS:
        if len(log.ops) == synced:
            log.sync(when(), main)
        else:
            log.write(when(), x, 0, b"x")

    def mark(name, how, span, at, did, **more):
        return {"name": name, "how": how, "run": 1, "begun": before(span[0]), "ended": None if span[1] is None else before(span[1]), "did": did,
                "open": [P], **({"group": {"at": at, "size": group}} if group else {}), **more}

    did = [["page", P, "the edit"]]
    marks = [mark("edit by hand", how, edit, 0, did, outcomes=[{"of": [], "did": []}, {"of": [0], "did": did}]),
             mark("save", VERSION, save, 1, [], **{"refused": True, "meant": [["page", P, "the save"]], **its})]
    return Ledger({("page", P): ["old"]}, marks if group else marks[::-1], log)


def test_design_refused_text_under_edit(repo):
    """The save's text lay on the disk before the edit came over it, and the cut
    takes the edit alone."""
    repo.save("old")

    def asked(there="the save", k=9, killed=False, first=None, **more):
        met, ledger = Counter(), refused_under(**more)
        if first:
            ledger = Ledger(ledger.base, [first, *ledger.marks], ledger.log)
        return [f.lost for f in oracles.o1(ledger, k, page(there), killed, repo.wiki, met)], met[limits.REFUSED_TEXT]

    found = ["page cut"], 0
    assert asked() == asked(k=6) == asked(edit=(3, None)) == asked(save=(0, None)) == ([], 1)
    assert asked("old") == asked("the edit") == ([], 0)
    assert asked("else") == asked("the sav") == found and asked("") == (["page empty"], 0) and asked(None) == (["page gone"], 0)
    assert asked(killed=True) == found                                              # a kill loses no edit
    assert asked(k=5) == ([], 0)                                                    # no edit had come over it yet: refused_running's
    assert asked(puts=("the save",)) == asked(puts=("the save", "else")) == found   # nor later, or another text
    assert asked(puts=("the save", "else", "the edit"), edit=(3, 9), save=(0, 10), k=11) == found       # it wasn't what the edit replaced
    assert asked(puts=("the save", "the edit", "the end"), k=11) == found           # nor was the edit the last
    assert asked(save=(3, 7)) == asked(save=(0, 5)) == asked(edit=(6, 8)) == found  # not put there by that save, answered before, not by that edit
    assert asked(refused=False) == asked(how=DRAFT) == asked(group=0) == found
    assert asked(times=[0.0] * 7 + [AGE + 1.0] * 5) == found                        # the system has the edit by then
    assert asked(synced=7) == found and asked(synced=9) == ([], 1)                  # synced before the cut, or after it
    # Another page's save, one of another text, one its user may not make, and a recording that doesn't say.
    for meant in ([["page", "main/q.md", "the save"]], [["page", P, "else"]], [], None):
        assert asked(meant=meant) == found
    # A save answered before it, whose text is gone again as the refused one comes: what that one replaced isn't what the page must hold.
    answered = {"name": "save", "how": VERSION, "run": 1, "begun": before(0), "ended": before(3), "did": [["page", P, "answered"]], "open": []}
    lost = {"puts": ("answered", "old", "the save", "the edit"), "save": (6, None), "edit": (9, None), "k": 12}
    assert asked(first=answered, **lost) == found
    repo.save("answered")
    assert asked(first=answered, **lost) == found
    assert asked(first=answered, **{**lost, "puts": ("else", "answered", "the save", "the edit")}) == ([], 1)
    repo.save("newer")
    assert asked() == ([], 1)                                                       # an older version
    repo.torn("HEAD~2:p.md")
    assert asked() == found                                                         # the text before both is in no version


def test_design_refused_save_running(repo):
    """The cut comes when the save has placed its text, and before the edit it
    is refused for later."""
    repo.save("old")

    def asked(there="the save", k=3, killed=False, by=VERSION, first=None, **more):
        met, ledger = Counter(), refused_under(**more)
        ledger.marks[1]["how"] = by
        if first:
            ledger = Ledger(ledger.base, [first, *ledger.marks], ledger.log)
        return [f.lost for f in oracles.o1(ledger, k, page(there), killed, repo.wiki, met)], met[limits.REFUSED_RUNNING]

    found = ["page cut"], 0
    assert asked() == asked(k=5) == asked(save=(0, None)) == ([], 1)
    assert asked("old") == ([], 0) and asked("") == (["page empty"], 0) and asked(None) == (["page gone"], 0)
    assert asked("the sav") == asked(k=2) == found                                  # not what it held then
    assert asked(killed=True) == found
    assert asked(save=(0, 3)) == asked(save=(3, 7), k=5, edit=(5, 6)) == found      # answered by then, or not put there by that save
    assert asked(refused=False) == asked(by=DRAFT) == found
    assert asked("the edit", puts=("the edit", "else")) == (["page old"], 0)        # a text a mark has is judged by that mark
    # Another page's save, one of another text, one its user may not make, and a recording that doesn't say.
    for meant in ([["page", "main/q.md", "the save"]], [["page", P, "else"]], [], None):
        assert asked(meant=meant) == found
    # A save answered before it, whose text is gone again as the refused one comes: what that one replaced isn't what the page must hold.
    answered = {"name": "save", "how": VERSION, "run": 1, "begun": before(0), "ended": before(3), "did": [["page", P, "answered"]], "open": []}
    lost = {"puts": ("answered", "old", "the save"), "save": (6, None), "edit": (9, None), "k": 9}
    assert asked(first=answered, **lost) == found
    repo.save("answered")
    assert asked(first=answered, **lost) == found
    assert asked(first=answered, **{**lost, "puts": ("else", "answered", "the save")}) == ([], 1)
    repo.save("newer")
    assert asked() == ([], 1)
    repo.torn("HEAD~2:p.md")
    assert asked() == found                                                         # the text before it is in no version


def refused_delete_beside(delete=(1, 7), edit=(3, 6), how=PLACE, synced=5, over=False, **its):
    """A delete takes p.md away, which held old, and syncs the folder (ops 1 and
    2); an edit makes it anew (3 and 4), and the delete is refused over it.
    synced: the op that syncs the folder after that. over: a file is renamed
    over the page instead of its removal, and another one over that (op 3)."""
    log = Log()
    main = log.there(0, "main", Inode(FOLDER, 0o755))
    for name in ("one", "two") if over else ():
        log.there(main, name, Inode(FILE, 0o644, b"the edit"))
    log.there(main, "p.md", Inode(FILE, 0o644, b"old"))
    x = log.there(0, "x", Inode(FILE, 0o644))
    when = lambda: (float(n := len(log.ops)), float(n), n, 2 * n, 2 * n + 1)
    log.write(when(), x, 0, b"x")
    log.rename(when(), main, "one", main, "p.md") if over else log.remove(when(), main, "p.md")
    log.sync(when(), main)
    if over:
        log.rename(when(), main, "two", main, "p.md")
    else:
        log.write(when(), log.make(when(), main, "p.md", FILE, 0o644), 0, b"the edit")
    while len(log.ops) < STEPS:
        log.sync(when(), main) if len(log.ops) == synced else log.write(when(), x, 0, b"x")

    def mark(name, how, span, at, did, **more):
        return {"name": name, "how": how, "run": 1, "begun": before(span[0]), "ended": None if span[1] is None else before(span[1]), "did": did,
                "open": [P], "group": {"at": at, "size": 2}, **more}

    did = [["page", P, "the edit"]]
    return Ledger({("page", P): ["old"]}, [mark("edit in place", how, edit, 0, did, outcomes=[{"of": [], "did": []}, {"of": [0], "did": did}]),
                                           {**mark("delete", VERSION, delete, 1, [], refused=True, meant=[["page", P, None]]), **its}], log)


def test_design_refused_delete_running(repo):
    """The cut comes when the delete has taken the page away, and before what a
    hand made there, which it is refused for later, is on the disk."""
    repo.save("old")

    def asked(there=None, k=5, killed=False, base="old", **more):
        met, ledger = Counter(), refused_delete_beside(**more)
        ledger.base["page", P] = [base]
        return [f.lost for f in oracles.o1(ledger, k, page(there), killed, repo.wiki, met)], met[limits.REFUSED_DELETE]

    found = ["page gone"], 0
    assert asked() == asked(k=2) == asked(k=3) == asked(k=4) == asked(delete=(1, None)) == ([], 1)
    assert asked("old") == asked("the edit") == ([], 0) and asked("else", how=SAFE) == (["page cut"], 0)
    assert asked(killed=True) == asked(k=3, killed=True) == found                   # a kill takes no edit, and leaves what was found
    assert asked(over=True) == found                                                # the page was never away
    assert asked(k=1) == found                                                      # nothing had taken it away
    assert asked(k=7) == asked(delete=(1, 5)) == asked(delete=(2, 7)) == found      # refused by then, or not taken away by that delete
    assert asked(k=6) == found and asked(k=6, synced=6) == ([], 1)                  # the edit is synced
    assert asked(how=VERSION) == asked(edit=(5, 6)) == found                        # no hand made it anew
    assert asked(refused=False) == asked(name="move page") == found
    for meant in ([["page", "main/q.md", None]], [["page", P, "else"]], [], None):
        assert asked(meant=meant) == found
    assert asked(base="answered") == found                                          # what it took away isn't what the page must hold
    repo.save("newer")
    assert asked() == ([], 1)                                                       # an older version
    repo.torn("HEAD~1:p.md")
    assert asked() == found                                                         # the text before is in no version


def refused_beside(name="save", **more):
    """A save refused as a person's git held the index, and that git's commit:
    their marks, the trace's word of it lying at 20 to 22."""
    group = lambda at: {"group": {"at": at, "size": 2}, "run": 1}
    return [{"name": "commit by hand", "how": PERSONS, "user": "hand", "begun": 12, "ended": 30, "did": [], "sha": SHA, "space": "main", **group(0)},
            {"name": name, "how": VERSION, "user": "bob", "begun": 10, "ended": 25, "did": [], "status": 500, "refused": True,
             "wrong": f"{name} by bob was answered 500: {limits.NOTHING_CHANGED}\n", **group(1), **more}]


HELD = HeldOut(22, "/edit/main/p6", "/w/main/.git/index.lock", 20, 1.2)


def test_design_persons_git_held():
    def met(outs=(HELD,), persons=None, **more):
        marks = refused_beside(**more)
        marks[0].update(persons or {})
        return limits.git_held(marks[1], marks, "/w", list(outs)) is not None

    assert met() and met(name="move page", outs=[replace(HELD, path="/rename/main/p6")]) and met(persons={"ended": None})
    assert not met(outs=[replace(HELD, held=1.0)]) and not met(outs=[replace(HELD, held=0.2)])        # Zonewiki was to wait for it
    said = refused_beside()[1]["wrong"]
    assert not met(wrong=said + "; and more") and not met(wrong=said.replace("Try again", "Wait")) and not met(wrong=said.replace("500", "503"))
    assert not met(refused=False) and not met(did=[["page", P, "x"]]) and not met(ended=None)
    assert not met(persons={"wrong": "no order of a, b leaves what is there: page main/p.md held x and holds y"})
    assert not met(outs=()) and not met(outs=[replace(HELD, path="/rename/main/p6")]) and not met(name="delete")        # another request's
    assert not met(begun=21) and not met(ended=22)                                                                      # before it, or after its answer
    assert not met(persons={"how": SAFE}) and not met(persons={"sha": None}) and not met(persons={"space": "dev"})
    assert not met(persons={"begun": 21}) and not met(persons={"ended": 20})


def test_a_refusal_beside_a_persons_git_is_counted_once_for_each_word_of_the_trace(tmp_path, monkeypatch):
    monkeypatch.setattr(oracles, "held_out", lambda text: [HELD] if text.read() == b"trace" else [])
    (tmp_path / "trace").write_bytes(b"trace")
    rec, marks = SimpleNamespace(folder=tmp_path, top="/w"), refused_beside()

    def asked(marks, rec=rec):
        met = Counter()
        return [f.op for f in oracles.live(marks, rec, met)], met[limits.GIT_HELD]

    assert asked(marks) == ([], 1) and asked(marks, None) == (["save"], 0)
    assert asked([{**m, "group": {**m["group"], "size": 3}} for m in marks] + [{**marks[1], "group": {"at": 2, "size": 3}}]) == (["save"], 1)
    alone = {k: v for k, v in marks[1].items() if k != "group"}
    assert asked([alone]) == (["save"], 0)
    (tmp_path / "trace").write_bytes(b"")
    assert asked(marks) == (["save"], 0)


def test_what_the_image_tells_is_read_from_its_note_and_its_branchs_log(repo):
    sha = repo.save("a")
    (repo.repo / ".git/zonewiki-saved.old").write_text('{"at":1}\n')
    (repo.repo / ".git/zonewiki-saved").write_text('{"made":"x"}\n[1]\n{"at":')
    told = oracles.told(repo.repo)
    assert told.note == [{"at": 1}, {"made": "x"}] and f" {sha} ".encode() in told.logged
    (repo.repo / ".git/HEAD").write_text("")
    assert oracles.told(repo.repo) == limits.Told(told.note)


def test_a_persons_lost_commit_excuses_its_own_repository_alone(judged, no_way_back):
    """Another space's line names it, and this one was left for another reason."""
    judged.repo.torn(judged.sha)
    other = LEFT_LOST.replace("{repo}", "/w/dev") + LEFT_LOST.replace("the lost commit {sha} isn't Zonewiki's, or not known to be", "a fault of the mending")
    for log in (other, "\n".join(reversed(other.splitlines())) + "\n"):
        verdict, found = judged(log=log)
        assert "O5 history broken: a fault of the mending" in found and not verdict.met[limits.PERSONS_COMMIT]
        verdict, found = judged(log=LEFT_LOST.replace("{sha}", OTHER).replace("{repo}", "/w/dev") + LEFT_LOST)
        assert found == [] and verdict.met[limits.PERSONS_COMMIT] == 1


def test_putoff_due_sync_forgotten(synced_at):
    def met(run=2, later=AGE, commit=(COMMIT, 2, 3, [])):
        times = [0.0, 0.0, 0.0] + [later] * (STEPS - 3)
        ledger = judged_ledger((DRAFT, 1, 2, "mine", {"open": [P]}), *([commit] if commit else []), (VERSION, 5, 7, "new", {"run": run}), times=times)
        found, met = oracles.o2(ledger, 9, page("new"), set())
        assert len(found) + met[limits.DUE_SYNC] == (1 if commit else 0)
        return bool(met)

    assert met() and not met(run=1) and not met(later=AGE + 0.1) and not met(commit=None)
    times = [0.0] * 5 + [AGE + 1] * (STEPS - 5)     # the pause right before the write over it
    ledger = judged_ledger((DRAFT, 1, 2, "mine", {"open": [P]}), (COMMIT, 2, 3, []), (VERSION, 5, 7, "new", {"run": 2}), times=times)
    assert len(oracles.o2(ledger, 9, page("new"), set())[0]) == 1
    synced_at(4)        # all of that .git
    assert not met()
    synced_at(8)        # only after the write over it
    assert met()


# judge() around a server that isn't one.

class ServedAsLeft:
    """What oracles.Serving is to judge(): a server that did says things to its
    log (did) and answers nothing: with error, or as one that has ended."""
    did, error, up = staticmethod(lambda folder, log: None), ConnectionRefusedError("refused"), True

    def __init__(self, folder, log):
        self.folder, self.log, self.took, self.late, self.proc = folder, log, 0.1, False, self
        type(self).did(folder, log)
        self.client = oracles.Asked(self, self) if hasattr(oracles, "Asked") else self

    def wait(self, limit):
        return 2

    def get(self, path, **more):
        raise self.error

    post = get

    def stop(self):
        pass


@pytest.fixture
def judged(repo, monkeypatch):
    """judge() of a wiki whose history is old commits, a person's (at 8 s,
    where the cut is at 10) and a save on it. A change spoils it before."""
    now = 1_700_000_000
    for n in range(3):
        repo.save(f"old {n}", at=now - 100 + n)
    sha = repo.save("by hand", name="q.md", at=now + 8)
    repo.save("new", at=now + 9)
    (repo.wiki / ".zone").mkdir()
    (repo.wiki / "config").write_text("")
    lines = oracles.lines_of(repo.wiki)
    marks = ((SAFE, 6, 7, [["page", "main/q.md", "by hand"]], {"open": ["main/q.md"]}), (PERSONS, 8, 9, [], {"sha": sha, "synced": False}), (VERSION, 9, 10, "new"))
    base = {("page", "main/q.md"): ["by hand"], ("page", P): ["old 2"]}

    def judge(change=lambda: None, log="", error=None, did=None, up=True, more=()):
        change()
        ledger = judged_ledger(*marks, *more, times=[float(now + i) for i in range(STEPS)])
        ledger.base = base
        save = next(its for its, _ in lines["main"] if its != marks[1][4]["sha"])
        ledger.log.ops[10].data = f'{{"made":"{save}","parent":"x"}}\n'.encode()      # the note's line that closes the save
        served = type("Served", (ServedAsLeft,), {"error": error or ServedAsLeft.error, "up": up, "did": staticmethod(
            did or (lambda folder, to: to.write_text((to.read_text() if to.exists() else "") + log.format(repo=repo.repo, sha=sha))))})
        monkeypatch.setattr(oracles, "Serving", served)
        verdict = oracles.judge(repo.wiki, ledger, 11, lines, repo.wiki / "config", repo.wiki / "log")
        return verdict, [f"{f.oracle} {f.lost}" for f in verdict.findings if f.lost != "died while serving"]

    judge.sha, judge.repo, judge.lines, judge.marks = sha, repo, lines, marks
    return judge


@pytest.fixture
def no_way_back(judged, monkeypatch):
    """judged's image has neither a note, by the recording, nor git's logs."""
    shutil.rmtree(judged.repo.repo / ".git/logs")
    monkeypatch.setattr(limits, "_needs_no_note", lambda *its: True)


LEFT_LOST = ("the history in {repo} isn't whole, or that can't be told, and was left as it is (the lost commit {sha} isn't Zonewiki's, "
             "or not known to be): saves there may not be committed; torn objects, if any, are in x\n")


@pytest.mark.parametrize("error, how", [(ConnectionResetError("reset"), "died while serving"), (TimeoutError("120 s"), "hung while serving")])
def test_a_server_that_answers_no_more_is_a_finding_beside_the_others(judged, error, how):
    verdict, found = judged(lambda: (judged.repo.repo / "p.md").write_text(""), "panic: no\n", error)
    assert "O1 page empty" in found and "O7 panic" in found and not verdict.errors
    said, = (f for f in verdict.findings if f.lost == how)
    assert "GET /admin" in said.said and "panic: no" in said.said and (how[:4] == "hung" or "ended with 2" in said.said)
    assert verdict.unasked["a save after the start: the server answers no more"] == 1


def test_a_git_that_cant_read_what_is_left_takes_no_finding_with_it(judged, monkeypatch):
    def spoil():
        (judged.repo.repo / "p.md").write_text("")
        (judged.repo.repo / ".git/index").write_bytes(b"no index")

    verdict, found = judged(spoil)
    assert found[:2] == ["O1 page empty", "O5 git can't read what the start left"] and not verdict.errors
    monkeypatch.setattr(oracles, "o5_kept", lambda *a: 1 / 0)       # and the harness's own fault
    verdict, found = judged()
    assert "O1 page empty" in found and "ZeroDivisionError" in verdict.errors[0]


def test_a_start_refused_still_has_its_texts_asked(judged):
    verdict, found = judged(lambda: (judged.repo.repo / "p.md").unlink(), up=False)
    assert found == ["O7 refused to start", "O1 page gone"]
    assert {said[:2] for said in verdict.unasked} == {"O2", "O3", "O4", "O5", "O6", "O7", "O8"}


BACK = ("a power cut broke the history in {repo}: refs/heads/main went back from a torn file to %s, its newest whole commit; "
        "commits given up: at most 1%s; the files are as they were\n")


def test_a_start_that_goes_back_keeps_a_persons_whole_commit_and_names_a_lost_one(judged):
    repo, sha = judged.repo, judged.sha
    under, log = repo.git("rev-parse", f"{sha}~1"), repo.repo / ".git/logs/refs/heads/main"

    def found(named="", did=lambda: None):
        def start(folder, log):
            (repo.repo / ".git/refs/heads/main").write_text(f"{under}\n")
            with open(log, "a") as said:
                said.write((BACK % (under, named)).format(repo=repo.repo))
        (repo.repo / ".git/refs/heads/main").write_text("")
        did()
        return [lost for lost in judged(did=start)[1] if "a person's" in lost]

    assert found() == found(f": {sha}") == ["O5 a person's whole commit left the branch"]
    repo.torn(sha)
    assert found() == ["O5 a person's lost commit isn't named"] and found(f": {sha}") == []
    assert found(did=lambda: log.write_bytes(b"".join(log.read_bytes().splitlines(True)[:-2]))) == []        # nothing there names it
    (repo.repo / ".git/zonewiki-saved").write_text(f'{{"at":1700000009,"head":"{sha}","files":{{}}}}\n')
    assert found() == ["O5 a person's lost commit isn't named"]


def test_a_persons_whole_commit_ahead_of_an_older_branch_file_is_put_back_or_named(judged):
    repo, sha = judged.repo, judged.sha
    branch, log, under = repo.repo / ".git/refs/heads/main", repo.repo / ".git/logs/refs/heads/main", repo.git("rev-parse", f"{judged.sha}~1")
    lost = "O5 a person's whole commit is neither on the branch nor named"
    old = lambda: branch.write_text(f"{under}\n")

    def forward(folder, log):
        branch.write_text(f"{sha}\n")
    assert lost in judged(old)[1] and lost not in judged(old, did=forward)[1]
    assert lost not in judged(old, "the log of refs/heads/main in {repo} leads to commits that the branch hasn't got: {sha}; it was left as it is\n")[1]
    assert lost in judged(old, "the log of refs/heads/main in {repo}-2 leads to commits that the branch hasn't got: {sha}; it was left as it is\n")[1]
    log.write_bytes(b"".join(log.read_bytes().splitlines(True)[:-2]))
    assert lost not in judged(old)[1]       # nothing there names it


@pytest.mark.parametrize("what", ["", "^{tree}", ":h.md"])
@pytest.mark.parametrize("how", ["missing", "empty", "no object"])
def test_a_persons_commit_git_shows_to_lack_something_isnt_whole(repo, how, what):
    repo.save("one")
    sha, unasked = repo.save("hand", "h.md"), Counter()
    asked = lambda: oracles.persons_whole(repo.repo, judged_ledger((PERSONS, 1, 2, [], {"sha": sha})), 9, "main", unasked)
    assert asked() == {sha}
    lost = repo.torn(f"{sha}{what}", b"no object" if how == "no object" else b"")
    if how == "missing":
        (repo.repo / ".git/objects" / lost[:2] / lost[2:]).unlink()
    assert asked() == set() and not unasked


@pytest.mark.parametrize("fault", ["exit 1", "exit 128", "kill -9 $$", "echo 'fatal: detected dubious ownership' >&2; exit 128",
                                   "echo 'error: unable to open loose object: Permission denied' >&2; echo 'fatal: bad object x' >&2; exit 128"])
def test_a_git_that_fails_doesnt_say_that_a_persons_commit_is_broken(judged, monkeypatch, tmp_path, fault):
    ledger, unasked = judged_ledger((PERSONS, 1, 2, [], {"sha": judged.sha})), Counter()
    (tmp_path / "bin").mkdir()
    (tmp_path / "bin/git").write_text(f"#!/bin/sh\n{fault}\n")
    (tmp_path / "bin/git").chmod(0o755)
    monkeypatch.setenv("PATH", f"{tmp_path}/bin:{os.environ['PATH']}")
    assert oracles.persons_whole(judged.repo.repo, ledger, 9, "main", unasked) == set()
    assert unasked == {"O5: whether a person's commit was whole after the cut, as git failed there": 1}
    monkeypatch.setenv("PATH", str(tmp_path / "none"))
    assert oracles.persons_whole(judged.repo.repo, ledger, 9, "main", unasked) == set() and unasked.total() == 2


def test_a_persons_commit_lost_hides_no_other_loss(judged, no_way_back):
    verdict, found = judged(lambda: judged.repo.torn(judged.sha), LEFT_LOST)
    assert found == [] and verdict.met[limits.PERSONS_COMMIT] == 1 and verdict.unasked["O6: saves of the last 40 s, as the history was left broken"] == 1
    # The save on it, a second old, is the last half minute's: that limit's.
    head = (judged.repo.repo / ".git/refs/heads/main").read_text().strip()
    (judged.repo.repo / ".git/objects" / head[:2] / head[2:]).unlink()
    verdict, found = judged(log=LEFT_LOST)
    assert found == [] and verdict.met == {limits.PERSONS_COMMIT: 1, limits.LAST_HALF_MINUTE: 1}


def test_a_persons_lost_commit_a_start_writes_anew_was_not_whole_in_the_cut(judged, no_way_back):
    """git writes the same tree again in a commit that fails later."""
    git = judged.repo.repo / ".git/objects"
    tree = judged.repo.git("rev-parse", f"{judged.sha}^{{tree}}")
    file = git / tree[:2] / tree[2:]
    whole = file.read_bytes()

    def left(folder, log):
        file.write_bytes(whole)
        with open(log, "a") as said:
            said.write(LEFT_LOST.format(repo=judged.repo.repo, sha=judged.sha))

    verdict, found = judged(lambda: judged.repo.torn(tree), did=left)
    assert found == [] and verdict.met[limits.PERSONS_COMMIT] == 1
    verdict, found = judged(did=left)           # whole as the cut left it: why was the history left?
    assert found and "O5 a whole history left as broken" in found[0] and not verdict.met[limits.PERSONS_COMMIT]


THIRD = "12" * 20


def test_design_save_under_persons_lost():
    line, went = [(SHA, 2), (OTHER, 1), (THIRD, 0)], (SHA, THIRD, {SHA, OTHER})
    is_open = {"at": 1, "head": THIRD, "files": {}}

    def met(went=went, note=(is_open,), logged=b"", torn=((SHA, 2),), given_up=OTHER, line=line, o1=True, space="main", later=AGE, more=(), closes=OTHER, **mark):
        ledger = judged_ledger((PERSONS, 1, 3, [], {"sha": SHA, "synced": False, **mark}), *more, times=[0.0] * 2 + [later] * (STEPS - 2),
                               written={4: ("q.md", '{"made":"%s"}' % closes)})
        return limits.save_passed(went, space, ledger, 5, SHA, given_up, list(torn), line, limits.Told(list(note), logged), o1)

    assert met() and met(note=[{"made": THIRD, "parent": FROM}, is_open], logged=f"{FROM} {THIRD} Zonewiki".encode())
    assert not met(synced=True) and not met(later=AGE + 0.1) and not met(space="dev") and not met(sha=FROM)      # no person's that the cut may take
    assert not met(torn=()) and not met(o1=False)
    assert not met(more=[(PERSONS, 0, 1, [], {"sha": OTHER, "synced": True})])              # a person's whole commit given up
    assert not met(given_up=THIRD) and not met(line=[line[0], (FROM, 1), *line[1:]])        # it doesn't stand right under
    assert not met(closes=THIRD)                                                            # its closing line was never written: the cut didn't take it
    assert not met(note=()) and not met(note=[is_open, {"made": OTHER, "parent": THIRD}]) and not met(note=[{**is_open, "head": OTHER}])   # its line is closed
    assert not met(logged=f"{THIRD} {OTHER} Zonewiki".encode()) and not met(logged=f"{OTHER} {SHA} hand".encode())      # the log names it
    assert not met(went=(SHA, THIRD, {SHA})) and not met(went=(SHA, FROM, {SHA, OTHER})) and not met(went=("", "", set()))     # not named, or elsewhere


@pytest.mark.parametrize("named, met", [(True, True), (False, False)])
def test_a_whole_save_given_up_with_a_persons_lost_commit_is_counted_once_both_are_named(judged, named, met):
    repo = judged.repo
    under, save = repo.git("rev-parse", "HEAD~2"), repo.git("rev-parse", "HEAD")
    # The save's commit under the person's: the fixture's the other way round.
    tree = repo.git("rev-parse", "HEAD^{tree}")
    whole_one = repo.git("commit-tree", f"{under}^{{tree}}", "-p", under, "-m", "save", at=1_700_000_007)
    persons = repo.git("commit-tree", tree, "-p", whole_one, "-m", "by hand", at=1_700_000_008)
    judged.lines["main"][:2] = [(persons, 1_700_000_008), (whole_one, 1_700_000_007)]
    judged.marks[1][4]["sha"] = persons
    (repo.repo / ".git/refs/heads/main").write_text(persons + "\n")
    (repo.repo / ".git/zonewiki-saved").write_text(json.dumps({"at": 1_700_000_007, "head": under, "files": {}}) + "\n")
    repo.torn(persons)

    def start(folder, log):
        (repo.repo / ".git/refs/heads/main").write_text(under + "\n")
        log.write_text(f"Zonewiki: a power cut broke the history in {repo.repo}: refs/heads/main went back from {persons} to {under}, its newest whole commit; "
                       f"commits given up: 2: {persons} {whole_one if named else save}; the files are as they were\n")

    verdict, found = judged(did=start)
    assert ("O5 a whole commit given up" in found) != met and bool(verdict.met[limits.SAVE_PASSED]) == met
    assert verdict.passed == ({"main": [persons, whole_one, under]} if met else {})


def test_a_start_that_goes_back_further_than_that_limit_says_is_found(judged):
    """The log says to the note's commit, and the branch is at the one before."""
    repo = judged.repo
    under, before = repo.git("rev-parse", "HEAD~2"), repo.git("rev-parse", "HEAD~3")
    whole_one = repo.git("commit-tree", f"{under}^{{tree}}", "-p", under, "-m", "save", at=1_700_000_007)
    persons = repo.git("commit-tree", "HEAD^{tree}", "-p", whole_one, "-m", "by hand", at=1_700_000_008)
    judged.lines["main"][:2] = [(persons, 1_700_000_008), (whole_one, 1_700_000_007)]
    judged.marks[1][4]["sha"] = persons
    (repo.repo / ".git/refs/heads/main").write_text(persons + "\n")
    (repo.repo / ".git/zonewiki-saved").write_text(json.dumps({"at": 1_700_000_007, "head": under, "files": {}}) + "\n")
    repo.torn(persons)

    def start(folder, log):
        (repo.repo / ".git/refs/heads/main").write_text(before + "\n")
        log.write_text(f"Zonewiki: a power cut broke the history in {repo.repo}: refs/heads/main went back from {persons} to {under}, its newest whole commit; "
                       f"commits given up: 2: {persons} {whole_one}; the files are as they were\n")

    assert "O5 a whole commit given up" in judged(did=start)[1]


def test_an_old_commit_lost_beside_a_persons_is_found(judged, no_way_back):
    old = judged.repo.git("rev-parse", "HEAD~3")
    judged.repo.torn(judged.sha)
    verdict, found = judged(lambda: judged.repo.torn(old), LEFT_LOST)
    assert found == ["O5 old commits gone"] and verdict.met[limits.PERSONS_COMMIT] == 1


def test_o2_is_asked_beside_a_persons_commit_lost(judged, no_way_back):
    judged.repo.torn(judged.sha)
    verdict, found = judged(log=LEFT_LOST, more=((SAFE, 2, 3, "a hand's", {"open": [P]}), (VERSION, 4, 5, "new")))
    assert "O2 safe text kept for the write" in found and verdict.met[limits.PERSONS_COMMIT] == 1


def test_o6_of_a_history_left_broken_asks_for_the_saves_of_before(repo):
    repo.save("old")
    (repo.repo / "p.md").write_text("new")
    ledger = judged_ledger((VERSION, 1, 3, "new"))
    for left, found in ((None, 1), (2.0, 1), (-1.0, 0)):
        assert len(oracles.o6(ledger, 9, repo.wiki, "main", {}, look(repo.wiki), set(), left=left)) == found


def test_a_save_is_as_old_as_its_first_change_not_as_the_pause_before_it(repo):
    repo.save("old")
    (repo.repo / "p.md").write_text("new")

    def asked(times):
        ledger = judged_ledger((VERSION, 2, 4, "new"), times=times)
        return len(oracles.o6(ledger, 9, repo.wiki, "main", {}, look(repo.wiki), set(), left=ledger.time(9) - AGE))

    assert asked([0.0] * 2 + [42.0] * (STEPS - 2)) == 0         # sent after the pause
    assert asked([0.0] * 3 + [42.0] * (STEPS - 3)) == 1         # before it
    assert asked([0.0, 0.0, 1.9, *[42.0] * (STEPS - 3)]) == 1 and asked([0.0, 0.0, 2.1, *[42.0] * (STEPS - 3)]) == 0


def test_when_an_operation_began():
    times = [0.0, 1.0, 50.0, 51.0, 99.0] + [100.0] * (STEPS - 5)
    ledger = judged_ledger((VERSION, 2, 4, "a"), (VERSION, 4, 4, []), (VERSION, 4, None, []), (VERSION, 4, None, "b", {"run": 2}), (VERSION, STEPS, None, []), times=times)
    # The second and third did nothing before their answer or the next run: they may be as old as the change before.
    assert [ledger.sent_at(i) for i in range(5)] == [50.0, 51.0, 51.0, 99.0, 100.0]


def test_a_persons_commit_right_after_a_pause_is_a_young_one():
    def met(times):
        ledger = judged_ledger((PERSONS, 2, 4, [], {"sha": SHA, "synced": False}), times=times, came=FROM)
        return limits.persons_commit(LOST, "main", ledger, 6, [(SHA, 0)], [(SHA, 0), (FROM, 0)], limits.Told(), True) == SHA

    assert met([0.0] * 2 + [42.0] * (STEPS - 2)) and not met([0.0] * 3 + [42.0] * (STEPS - 3))


def test_a_whole_history_the_start_calls_broken_is_a_finding(judged):
    verdict, found = judged(log=LEFT_LOST.replace("the lost commit {sha} isn't Zonewiki's, or not known to be", "some (new) bug"))
    assert found == ["O5 a whole history left as broken: some (new) bug"] and verdict.findings[0].op == "commit by hand, not synced yet"
    # One whose reason names a commit is keyed by whose that is: here Zonewiki's.
    other = judged.repo.git("rev-parse", "HEAD")
    verdict, _ = judged(log=LEFT_LOST.replace("{sha}", other))
    assert verdict.findings[0].op == "none"


def test_one_cause_is_one_key_whatever_the_process_and_the_folder():
    said = "the history in {0} isn't whole, or that can't be told, and was left as it is (open {0}/.git/objects/pack/.tmp-{1}-pack-{2}.pack: no such file or directory): saves"
    whys = {oracles._why(said.format(f"/work/{at}/main", pid, sha * 40) + " there may not be committed; torn objects, if any, are in x\n", oracles.Path(f"/work/{at}/main"), "")
            for at, pid, sha in (("epoch-20/image-0", 45270, "a"), ("judge/image", 1056550, "b"))}
    assert whys == {"open .git/objects/pack/.tmp-N-pack-N.pack: no such file or directory"}


# A person's whole commit on one of Zonewiki's the cut lost.

STANDS = LEFT_LOST.replace("the lost commit {sha} isn't Zonewiki's, or not known to be", "someone else's commit {sha} is newer than the last save")


STOOD = f"someone else's commit {SHA} stood on the branch, or beside it, and isn't on the way back"


def test_design_a_commit_given_up_before_lies_beside():
    def met(reason=STOOD, line=((OTHER, 1),), o1=True, k=6, brought=(), gave_up=(), closes=OTHER, start=3, how=SAFE, said=2, heads={}):
        ledger = judged_ledger((SAFE, 1, start, [], {"name": "start"}), (how, 4, 5, [], {"sha": SHA}), written={4: ("q.md", '{"made":"%s"}' % closes)})
        ledger.brought, ledger.gave_up = Brought(given_up=set(brought)), [(said, "main", GaveUp("/w/main", FROM, set(gave_up)))]
        return limits.given_up_beside(reason, ledger, k, heads, list(line), o1)

    assert met(brought=[SHA]) and met(gave_up=[SHA]) and met(closes=SHA)
    assert not met() and not met(brought=[OTHER])                       # nothing says whose it is
    assert not met(gave_up=[SHA], k=2)                                  # the start that gave it up wasn't answered at the cut
    there = {"gave_up": [SHA], "start": 5, "k": 3, "heads": {"main": FROM}}
    assert met(**there) and met(**{**there, "said": 3})                 # but it had put the branch back, and said so
    assert not met(**{**there, "said": 4})                              # it said so only later
    for heads in ({"main": THIRD}, {"main": ""}, {"dev": FROM}, {}):    # the cut took the branch it wrote
        assert not met(**{**there, "heads": heads})
    for its in ({"closes": SHA}, {"brought": [SHA]}, {"gave_up": [SHA]}):
        assert not met(**its, line=[(SHA, 2), (OTHER, 1)])              # the branch has it, or has it again
    for its in ({"brought": [SHA]}, {"gave_up": [SHA]}, {"closes": SHA}):
        assert not met(**its, how=PERSONS) and not met(**its, o1=False)
        assert not met(**its, reason=BESIDE) and not met(**its, reason=ON_SAVED) and not met(**its, reason=f"{STOOD}, and more") and not met(**its, reason=LOST)


def test_the_commits_a_start_gave_up_are_read_from_its_line():
    line = "Zonewiki: a power cut broke the history in /w/main: refs/heads/m went back from a torn file to %s, its newest whole commit; %s; the files are as they were\n"
    assert given_up_in(line % (FROM, f"commits given up: 1: {SHA}") + line % (FROM, f"commits given up: at most 2: {OTHER}")) == {SHA, OTHER}
    torn = line.replace("in /w/main", "in /w/~/bob/home")
    assert gave_up_in(torn % (FROM, f"commits given up: 1: {SHA}")) == [GaveUp("/w/~/bob/home", FROM, {SHA})]
    assert gave_up_in(line.replace("went back from", "went from") % (FROM, f"commits given up: 1: {SHA}"))[0].to == ""        # words not known
    by_hand = f"commits given up: 2: {SHA} {OTHER}; the files are as they were; not noted as Zonewiki's: {SHA}: if somebody committed that by hand, its changes"
    assert given_up_in(line % (FROM, by_hand)) == {OTHER}       # maybe a person's
    assert given_up_in(line % (FROM, "commits given up: at most 1") + line % (FROM, f"left out: {SHA}") + f"commits given up: 1: {SHA}\n") == set()


def test_a_commit_given_up_before_is_counted_where_the_history_is_left(judged, monkeypatch):
    log = STANDS.replace("is newer than the last save", "stood on the branch, or beside it, and isn't on the way back").replace("{sha}", OTHER)
    assert judged(log=log)[0].met[limits.GIVEN_UP] == 0
    monkeypatch.setattr(limits.Ledger, "given_up", lambda self, k, heads: {OTHER} if heads["main"] else set())
    verdict, found = judged(log=log)
    assert verdict.met[limits.GIVEN_UP] == 1 and found == []


class BehindLog:
    """A cut on another one's: the base is at N, a person's whole commit on a
    save's, but both git logs end before that save (at the commit under it).
    In the run a person commits on N, then a save; the cut empties the branch's
    file and takes both commits and all the logs had of them. A test turns one
    thing round."""

    def __init__(self, folder, logged=1, base=lambda its: None, early=False):
        """logged: the lines the base's logs have; base: spoils the base alone;
        early: the person's commit lay there already."""
        now = 1_700_000_000
        self.repo = repo = JudgedRepo(folder)
        self.git = repo.repo / ".git"
        self.logs, self.branch = [self.git / "logs/refs/heads/main", self.git / "logs/HEAD"], self.git / "refs/heads/main"
        self.saves = [repo.save("one", at=now - 700), repo.save("two", at=now - 699)]
        self.n = repo.save("by hand", name="q.md", at=now - 698)
        kept = b"".join(self.logs[0].read_bytes().splitlines(True)[:logged])
        for log in self.logs:
            log.write_bytes(kept)
        if early:
            self.x = repo.save("later by hand", name="q.md", at=now + 1)
            self.back(kept)
        files = {path: path.read_bytes() for path in self.git.rglob("*") if path.is_file()}
        base(self)
        self.log = snapshot(folder)
        n = self.log.there(0, "x", Inode(FILE, 0o644))
        for path, data in files.items():
            path.chmod(0o644)
            path.write_bytes(data)
        if early:
            self.branch.write_text(f"{self.x}\n")
        else:
            self.x = repo.save("later by hand", name="q.md", at=now + 1)
        self.y = repo.save("three", at=now + 2)
        self.line = oracles.lines_of(folder)["main"]
        self.whole = [log.read_bytes() for log in self.logs]        # with nothing lost
        self.objects = {sha: (self.git / "objects" / sha[:2] / sha[2:]).read_bytes() for sha in (self.x, self.y)}
        self.back(kept)
        self.branch.write_text("")
        repo.torn(self.x)
        repo.torn(self.y)
        self.add = lambda i, t: self.log.write((now + t, now + t, i, 2 * i, 2 * i + 1), n, 0, b"x")

    def back(self, kept):
        self.branch.write_text(f"{self.n}\n")
        for log in self.logs:
            log.write_bytes(kept)

    def spare(self, sha):
        (self.git / "objects" / sha[:2] / sha[2:]).write_bytes(self.objects[sha])

    def beside(self, log):
        """The log with a way to N and back before its last line."""
        old, by = self.saves[0], "u <u@example.com> 1 +0000\t"
        return f"{old} {self.n} {by}commit: x\n{self.n} {old} {by}reset: moving to HEAD~1\n".encode() + log

    def note(self, *lines):
        (self.git / "zonewiki-saved").write_text("".join(json.dumps(line) + "\n" for line in lines))

    def recorded(self, name, line):
        """A saved note that lay there with nothing lost."""
        git = state(self.log, whole(self.log, 0))["main/.git"].inode
        self.log.there(git, name, Inode(FILE, 0o644, json.dumps(line).encode() + b"\n"))

    def met(self, words=STOOD, o1=True, later=5, space="main", why="", **mark):
        """why: what git says as it is asked what N reaches."""
        for i in range(STEPS):
            self.add(i, i if i < 3 else later + i)
        ledger = Ledger({}, [{"name": PERSONS, "how": PERSONS, "run": 1, "begun": before(1), "ended": before(2), "did": [], "open": [], "sha": self.x, "synced": False, **mark}], self.log)
        head = oracles.history(self.repo.repo, check=False).head
        return limits.log_behind(words.replace(SHA, self.n), space, ledger, 5, head, oracles.rest(self.repo.repo, self.line)[1], [list(its) for its in self.line],
                                 oracles.told(self.repo.repo), lambda sha: (oracles.reachable(self.repo.repo, sha)[0], why), o1)


def test_design_log_behind(tmp_path):
    def its(**how):
        (folder := tmp_path / str(len(list(tmp_path.iterdir())))).mkdir()
        return BehindLog(folder, **how)

    def after(change, **how):
        change(one := its())
        return one.met(**how)

    assert its().met() and its().met(words=BESIDE)
    assert after(lambda one: one.note({"at": 1, "head": one.x, "files": {}}, {"made": one.y, "parent": one.x}))         # the note of the save on theirs
    assert after(lambda one: one.branch.write_text(f"{one.y}\n")) and after(lambda one: one.logs[0].write_bytes(one.logs[0].read_bytes() + b"\0" * 9))
    assert its(logged=2).met()
    # The base.
    assert not its(logged=3).met()                                      # its log wasn't behind
    assert not its(logged=0).met()                                      # there was none
    assert not its(base=lambda one: one.logs[0].write_bytes(one.logs[0].read_bytes()[:-1])).met()                       # its last line wasn't whole
    assert not its(base=lambda one: one.branch.write_text(f"{one.saves[1]}\n")).met()                                   # its branch wasn't there
    for rev in ("HEAD", "HEAD:q.md", "HEAD~2:p.md"):
        assert not its(base=lambda one, rev=rev: one.repo.torn(rev)).met(), rev                                         # its history wasn't whole
    assert not its(early=True).met()                                    # what is lost lay there before the run
    # The image: what is lost.
    for rev in ("HEAD", "HEAD:q.md", "HEAD~2:p.md"):
        assert not after(lambda one, rev=rev: one.repo.torn(rev.replace("HEAD", one.n))), rev                           # so is N, or something under it
    assert not its().met(why="git cat-file broke off")                  # or that can't be told
    assert not after(lambda one: one.spare(one.y))                      # the save on theirs is whole itself
    assert not after(lambda one: None, o1=False)
    assert not after(lambda one: setattr(one, "x", one.y))              # the first commit on N is a save's
    assert not its().met(sha=OTHER) and not its().met(space="dev") and not its().met(synced=True)
    assert not its().met(later=AGE + 2)                                 # theirs is older than a cut takes
    # A way back that the start could have gone by its own rules.
    assert not after(lambda one: one.branch.write_text(f"{one.n}\n"))
    assert not after(lambda one: one.logs[0].write_bytes(one.whole[0])) and not after(lambda one: one.logs[1].write_bytes(one.whole[1]))
    assert not after(lambda one: one.note({"at": 1, "head": one.n, "files": {}})) and not after(lambda one: one.note({"made": one.n, "parent": one.saves[1]}))
    there_and_back = its(base=lambda one: [log.write_bytes(one.beside(log.read_bytes())) for log in one.logs])
    there_and_back.logs[0].write_bytes(there_and_back.beside(there_and_back.logs[0].read_bytes()))
    assert not there_and_back.met()                                     # the base's log says that the branch had left N
    assert not after(lambda one: one.logs[0].write_bytes(one.logs[0].read_bytes() + one.whole[0].splitlines(True)[-1]))     # a line of the run's is there
    assert not after(lambda one: one.logs[1].unlink())                  # HEAD's log, which the base had, is gone
    shorter = its(logged=2)
    shorter.logs[0].write_bytes(shorter.whole[0].splitlines(True)[0])
    assert not shorter.met()                                            # the log lost more than the run's
    for its_note in ("zonewiki-saved", "zonewiki-saved.old"):           # the note that lay there at the cut named it, and is lost
        (one := its()).recorded(its_note, {"at": 1, "head": one.n, "files": {}})
        assert not one.met()
    (one := its()).recorded("zonewiki-saved", {"at": 1, "head": one.x, "files": {}})
    assert one.met()
    # Other words, or of another commit.
    for words in (ON_SAVED, LOST, TORN, f"{STOOD}, and more", STOOD.replace(SHA, OTHER), f"someone else's commit {SHA} is newer than the last save"):
        assert not its().met(words=words), words


def test_a_log_behind_the_branch_is_counted_where_the_history_is_left(judged, monkeypatch):
    log = STANDS.replace("is newer than the last save", "stood on the branch, or beside it, and isn't on the way back").replace("{sha}", OTHER)
    asked = []
    monkeypatch.setattr(limits, "log_behind", lambda reason, space, *its: asked.append((reason, space, its[-1])) or True)
    verdict, found = judged(log=log)
    assert verdict.met[limits.LOG_BEHIND] == 1 and found == [] and asked == [(STOOD.replace(SHA, OTHER), "main", True)]


def test_only_a_reason_in_known_words_is_met_on_a_lost_commit():
    commit = f"someone else's commit {SHA}"
    known = (LOST, f"the commit {SHA} is whole itself and stands on what is lost; it isn't Zonewiki's, or not known to be", ON_SAVED, BESIDE,
             f"{commit} is newer than the last save", f"{commit} stood on the branch, or beside it, and isn't on the way back",
             f"the branch's log ends at {SHA}, which isn't Zonewiki's")
    taken = f"the commit {SHA} isn't broken itself, and not known to be as the last save made it"
    assert limits.persons_on_lost(taken, {SHA, OTHER}, True, {SHA}, {SHA}) and not limits.persons_on_lost(taken, {SHA, OTHER}, False, {SHA}, {SHA})
    assert not limits.persons_on_lost(taken, {SHA, OTHER}, True, {SHA}, {OTHER}) and not limits.persons_on_lost(taken, {OTHER}, True, {SHA}, {SHA, OTHER})
    assert not limits.persons_on_lost(f"{taken}, and more", {SHA}, True, {SHA}, {SHA})
    for reason in known:
        assert limits.persons_on_lost(reason, {SHA}, True, {SHA}) and not limits.persons_on_lost(reason, {SHA}, False, {SHA}) and not limits.persons_on_lost(reason, {OTHER}, True, {SHA})
        assert not limits.persons_on_lost(f"{reason}, and more", {SHA}, True, {SHA})
    for reason in ("", f"{commit} is something new", f"whether {commit}, beside the way back, is whole itself can't be told", f"the branch came to {SHA} from {OTHER}, which is lost, so what that stood on can't be told"):
        assert not limits.persons_on_lost(reason, {SHA, OTHER}, True, {SHA})
    assert not limits.persons_on_lost(known[-1], {SHA}, True, {OTHER})      # a save's, which the note should name


def test_the_limits_words_are_the_repairs():
    """Each wording is in the Go code, its id left out."""
    go = "".join(path.read_text() for path in (oracles.REPO / "go/internal/gitrepo").glob("mend*.go"))
    for words in ("the lost commit %s isn't Zonewiki's, or not known to be", "the commit %s is whole itself and stands on what is lost; it isn't Zonewiki's, or not known to be",
                  "someone else's commit %s %s", "stands on the last save's or beside it", "is newer than the last save", "is newer than what is lost, and isn't on the way back",
                  "stood on the branch, or beside it, and isn't on the way back", "the branch's log ends at %s, which isn't Zonewiki's",
                  " isn't broken itself, and not known to be as the last save made it", TORN):
        assert f'"{words}"' in go, words


TAKEN = "the commit {sha} isn't broken itself, and not known to be as the last save made it"


def on_lost_met(judged, change, log=STANDS):
    verdict, found = judged(change, log)
    return verdict.met[limits.ON_LOST], found


@pytest.mark.parametrize("how", ["missing", "empty", "unreadable"])
def test_a_persons_whole_commit_on_a_lost_one_is_the_limits(judged, how):
    under = judged.repo.git("rev-parse", f"{judged.sha}~1")
    path = judged.repo.repo / ".git/objects" / under[:2] / under[2:]

    def lose():
        path.chmod(0o644)
        path.unlink() if how == "missing" else path.write_bytes(b"" if how == "empty" else b"no object")

    met, found = on_lost_met(judged, lose)
    # The commit under it is 98 s old at the cut, and so its loss is a finding.
    assert met == 1 and found == ["O5 old commits gone"]
    assert on_lost_met(judged, lambda: None, STANDS.replace("someone else's commit {sha} is newer than the last save", TAKEN)) == (met, found)


def test_only_a_persons_whole_commit_on_a_lost_one_is_the_limits(judged):
    repo, under = judged.repo, judged.repo.git("rev-parse", f"{judged.sha}~1")
    left = "O5 a whole history left as broken: someone else's commit N is newer than the last save"
    assert on_lost_met(judged, lambda: None) == (0, [left])                 # its parents are whole
    repo.torn(under)
    assert on_lost_met(judged, lambda: None, STANDS.replace("{sha}", "ab" * 20))[0] == 0      # the log speaks of another
    assert on_lost_met(judged, lambda: None, STANDS.replace("someone else's commit {sha}", "a file"))[0] == 0     # or of none
    assert on_lost_met(judged, lambda: (repo.repo / "p.md").write_text(""))[0] == 0     # a text is lost
    (repo.repo / "p.md").write_text("new")
    assert on_lost_met(judged, lambda: repo.torn(f"{judged.sha}:q.md"))[0] == 0         # it isn't whole itself


def test_what_stands_on_a_lost_commit_is_read_from_the_objects(repo):
    old, first, second = (repo.save(text) for text in ("old", "one", "two"))
    marks = [(how, n, n + 1, [], {"sha": sha, "space": "main", "open": [P] * (how == SAFE)})
             for n, sha in ((1, first), (4, second)) for how, n in ((SAFE, n), (PERSONS, n + 1))]
    asked = lambda k=9, space="main": oracles.on_lost(repo.repo, judged_ledger(*marks), k, space)
    assert asked() == set()
    repo.torn(old)
    assert asked() == {old, first, second} and asked(4) == {old, first} and asked(space="dev") == set()
    repo.torn(first)        # a person's own, which the cut may lose
    assert asked() == {first, second}
    marks = [(how, i, j, did, {**more, "synced": True}) for how, i, j, did, more in marks]
    assert asked() == set()                             # or may not


def test_a_commit_on_a_whole_history_stands_on_no_lost_one(repo):
    repo.save("one"), repo.save("two", "a.md")
    aside, sha = repo.git("commit-tree", "HEAD^{tree}", "-p", "HEAD", "-m", "aside"), repo.save("hand", "h.md")
    repo.torn(aside)
    marks = (SAFE, 1, 2, [], {"open": ["main/h.md"]}), (PERSONS, 3, 4, [], {"sha": sha})
    assert oracles.on_lost(repo.repo, judged_ledger(*marks), 9, "main") == set()


def test_a_commit_stands_on_a_lost_one_also_over_whole_saves(repo):
    lost, between, sha = repo.save("one"), repo.save("two", "a.md"), repo.save("hand", "h.md")
    marks = (SAFE, 1, 2, [], {"open": ["main/h.md"]}), (PERSONS, 3, 4, [], {"sha": sha})
    asked = lambda *marks: oracles.on_lost(repo.repo, judged_ledger(*marks), 9, "main")
    repo.torn(lost)
    assert asked(*marks) == {lost, sha}                 # the save between is whole itself, and no reason
    repo.torn(f"{between}:a.md")
    assert asked(*marks) == {lost, between, sha}        # a text of its own commit's tree, and not its own
    assert asked(marks[1]) == set()                     # which page it committed isn't known
    repo.torn(f"{sha}:h.md")
    assert asked(*marks) == set()


def test_what_a_lost_save_stands_on_over_a_whole_one_is_no_reason(repo):
    deeper, _, lost, sha = repo.save("one"), repo.save("two", "a.md"), repo.save("three", "b.md"), repo.save("hand", "h.md")
    repo.torn(deeper), repo.torn(f"{lost}^{{tree}}")
    marks = (SAFE, 1, 2, [], {"open": ["main/h.md"]}), (PERSONS, 3, 4, [], {"sha": sha})
    assert oracles.on_lost(repo.repo, judged_ledger(*marks), 9, "main") == {lost, sha}


@pytest.mark.parametrize("what", ["", ":a.md"])
def test_a_commit_stands_on_a_save_that_is_there_and_not_whole(repo, what):
    """what: the save's tree, or a text of it, which the person's commit has otherwise."""
    old, save = repo.save("one"), repo.save("two", "a.md")
    lose = repo.git("rev-parse", f"{save}{what or '^{tree}'}")
    repo.save("three", "a.md")
    under, sha = repo.git("rev-parse", "HEAD"), repo.save("hand", "h.md")
    commit = (PERSONS, 3, 4, [], {"sha": sha})
    asked = lambda *more: oracles.on_lost(repo.repo, judged_ledger((SAFE, 1, 2, [], {"open": ["main/h.md"]}), commit, *more), 9, "main")
    repo.torn(lose)
    assert asked() == {sha, save}                                       # the save right under it is whole itself, and passed over
    repo.torn(f"{under}^{{tree}}")
    assert asked() == {sha, under, save}                                # not the whole one the way ends at
    assert asked((PERSONS, 5, 6, [], {"sha": under, "synced": True})) == set()      # a person's own that the cut can't take
    assert asked((PERSONS, 5, 6, [], {"sha": save, "synced": True})) == {sha, under}    # nor is that one named
    assert old not in asked()


def test_a_persons_commit_of_a_deletion_is_whole_where_its_tree_says_so(repo):
    (repo.repo / "deep").mkdir()
    repo.save("q", name="deep/q.md")
    under = repo.save("one")
    (repo.repo / "deep/q.md").unlink()
    (repo.repo / "deep/r.md").write_text("r")
    repo.git("add", "-A")
    repo.git("commit", "-q", "-m", "by hand")
    sha = repo.git("rev-parse", "HEAD")

    def asked(gone):
        marks = (REMOVED, 1, 2, [["page", gone, None]], {"open": [gone]}), (PERSONS, 3, 4, [], {"sha": sha, "synced": True})
        return oracles.on_lost(repo.repo, judged_ledger(*marks), 9, "main")

    assert asked("main/deep/q.md") == set()             # what it stands on is whole
    repo.torn(under)
    assert asked("main/deep/q.md") == {under, sha} and asked("main/deep/r.md") == set()     # the one it has all the same
    before = (SAFE, 1, 2, [], {"open": ["main/deep/q.md"]}), (PERSONS, 3, 4, [], {"sha": sha, "synced": True})      # deleted before the run
    assert oracles.on_lost(repo.repo, judged_ledger(*before), 9, "main") == {under, sha}
    repo.torn(f"{sha}:deep")
    assert asked("main/deep/q.md") == set()             # whether it is gone can't be read


def test_a_task_file_an_old_version_has_is_not_uncommitted(repo):
    # A branch a cut left without its commit has every file otherwise.
    (repo.repo / "_tasks").mkdir()
    repo.save("[]", "_tasks/tasks.json")
    objects = oracles.history(repo.repo).objects
    (repo.repo / ".git/refs/heads/main").unlink()
    for text, found in (("[]", 0), ("[ ]", 1)):
        (repo.repo / "_tasks/tasks.json").write_text(text)
        assert len(oracles.o6(judged_ledger(), 9, repo.wiki, "main", {}, look(repo.wiki), objects, left=float("inf"))) == found


def test_a_commit_git_refused_is_no_commit_a_cut_may_lose():
    commit = {"sha": None, "refused": True, "space": "main"}
    ledger = judged_ledger((VERSION, 1, 2, "x"), (PERSONS, 3, 4, [], commit), (PERSONS, 5, None, [], {"sha": SHA, "space": "main"}))
    assert limits._late(ledger, 9, "main") == limits._unsynced(ledger, 9, "main") == {SHA}


def test_what_is_gone_is_served_as_gone_and_what_is_there_whole(judged):
    said = {"/page/main/p": (200, "zqt-1-1. zqt-1-2."), "/page/main/q": (404, "No such page")}

    class Answer:
        def __init__(self, status, text):
            self.status_code, self.text, self.headers = status, text, {"Location": text} if status == 302 else {}

        def get_data(self, as_text=False):
            return self.text if as_text else self.text.encode()

        def get_json(self):
            return []

    class Server:
        def get(self, path, **more):
            return Answer(*said.get(path, (200, "")))

        client = property(lambda self: self)

    ledger = judged_ledger((VERSION, 1, 2, "old"), (VERSION, 3, 4, [["page", "main/q.md", None], ["page", P, "x"], ["upload", "main/_assets/a.bin", "1 a"]], {"run": 2}))
    there = {("page", P): ["zqt-1-1.\n\nzqt-1-2.\n"], ("upload", "main/_assets/a.bin"): [f"1 {hashlib.sha256(b'a').hexdigest()}"]}

    def found():
        v = oracles.Verdict()
        oracles._served(Server(), oracles.access.Rights(ledger, 9, ledger.allowed(9), there), v)
        return [f.said.split(" was")[0] for f in v.findings]

    assert found() == ["GET /_assets/a.bin"]
    said["/_assets/a.bin"] = 200, "a"
    assert found() == []
    for gone in ((200, '<form action="/restore-deleted/main/q/1">'), (302, "/edit/main/q")):
        said["/page/main/q"] = gone
        assert found() == []
    said.update({"/page/main/q": (200, "text"), "/page/main/p": (200, "zqt-1-1.")})
    assert sorted(found()) == ["GET /page/main/p", "GET /page/main/q"]


@pytest.mark.parametrize("task_in, serves, found", [
    (["main"], "a", 0), (["main"], "b", 1), (["main"], None, 1), ([], None, 0), ([], "a", 1), (["dev"], "b", 0), (["dev", "main"], None, 0)])
def test_a_tasks_own_file_is_served_whole_where_its_task_is(task_in, serves, found):
    """task_in: the spaces its task lies in; elsewhere the address is of another file."""
    name = "main/_tasks/files/t/_assets/x.bin"

    class Server:
        def get(self, path, **more):
            text = serves if path == "/_tasks/files/t/_assets/x.bin" else ""
            return SimpleNamespace(status_code=404 if text is None else 200, headers={}, get_json=lambda: [{"id": "t"}] if task_in else [],
                                   get_data=lambda as_text=False: (text or "") if as_text else (text or "").encode())

        client = property(lambda self: self)

    value = f"1 {hashlib.sha256(b'a').hexdigest()}"
    ledger = judged_ledger((VERSION, 1, 2, [["upload", name, value]]))
    there = {("upload", name): [value], **({("task", "t"): [json.dumps(["T", "", False, "l" if s == "main" else f"{s}/l"]) for s in task_in]} if task_in else {})}
    v = oracles.Verdict()
    oracles._served(Server(), oracles.access.Rights(ledger, 9, ledger.allowed(9), there), v)
    assert len([f for f in v.findings if "_tasks/files" in f.said]) == found


def test_a_start_that_didnt_check_leaves_o6_unasked_and_counted(judged):
    (judged.repo.repo / ".git/zonewiki-saved").write_text("{}\n")
    verdict, found = judged(log="the history in {repo} isn't checked for what a power cut broke: no\n")
    assert found == [] and verdict.unasked["O6: saves of the last 40 s, as the start didn't check the history"] == 1


# What an operation may do.

def test_an_operation_does_its_own_thing_whole_or_not_at_all():
    page, other, upload = ("page", P), ("page", "main/q.md"), ("upload", "main/_assets/a.bin")
    had = {page: ["old"], other: ["other"], ("task", "t"): ["open"], ("task", "two"): ["open", "closed"]}

    def right(want, *did, answered=False):
        return not ledgers.beyond([[*thing, value] for thing, value in did], had, want, answered)

    save = {page: {"new"}}
    assert right(save) and right(save, (page, "new")) and right(save, (page, "new"), answered=True)
    assert not right(save, answered=True)                               # answered, and nothing came of it
    assert not right(save, (page, "")) and not right(save, (page, "ne")) and not right(save, (page, None))
    assert not right(save, (other, None)) and not right(save, (page, "new"), (other, ""))
    assert not right({}, (page, None), answered=True) and right({}, answered=True)      # a start, a stop, a commit
    delete = {page: {None}}
    assert right(delete, (page, None), answered=True) and not right(delete, answered=True) and not right(delete, (page, ""))
    made = {("upload", None): {"1 a"}}
    assert right(made, (upload, "1 a"), answered=True) and not right(made, answered=True) and not right(made, (upload, "0 b"))
    assert not right({upload: {"1 a"}}, answered=True)
    # A close of a task that is closed changes nothing; one moved by a killed
    # write is in two files, and later in one.
    task, two = ("task", "t"), ("task", "two")
    assert right({task: {"open"}}, answered=True) and not right({task: {"closed"}}, answered=True)
    assert right({task: {"closed"}}, (task, "closed\nopen")) and not right({task: {"closed"}}, (task, "closed\nopen"), answered=True)
    assert not right({task: {"closed"}}, (task, None)) and not right({task: {"closed"}}, (task, "else\nopen"))
    assert right({}, (two, "closed"), answered=True) and not right({}, (two, None), answered=True) and not right({}, (two, "x"), answered=True)


def test_a_task_a_kill_left_in_two_files_is_there_as_either():
    ledger = judged_ledger((VERSION, 1, None, [["task", "t", "closed\nopen"]]), base=())
    for there in (["open"], ["closed"], ["closed", "open"]):
        assert oracles.o1(ledger, 9, {("task", "t"): there}, killed=True) == []


class KilledSession:
    """A session whose server is killed at a request, after spoil()."""

    def __init__(self, spoil):
        self.marks, self.spoil = [], spoil

    def length(self):
        return 1

    def ask(self):
        self.spoil()
        raise ConnectionResetError

    def kill(self, group=False):
        pass

    settle = kill


@pytest.mark.parametrize("text, other, wrong", [("whole", "q", False), ("", "q", True), ("whole", None, True), ("old", "q", False)])
def test_what_a_kill_spoils_is_wrong(repo, text, other, wrong):
    repo.save("old")
    repo.save("q", "q.md")

    def spoil():
        (repo.repo / "p.md").write_text(text)
        if other is None:
            (repo.repo / "q.md").unlink()

    plan = ops.Epoch(random.Random(1), "zqt-1")
    plan.s, plan.wiki, plan.there, plan.open = KilledSession(spoil), repo.wiki, look(repo.wiki), []
    plan.do("save", VERSION, plan.s.ask, {("page", P): {"whole"}}, kill=0.0)
    mark, = plan.s.marks
    assert ("wrong" in mark) == wrong and mark["ended"] is None
    plan.do("start", "", lambda: (repo.repo / "p.md").unlink())     # a start that loses a page
    assert "had no part in" in plan.s.marks[-1]["wrong"]


@pytest.mark.parametrize("own, name", [(False, "hand"), (True, "Zonewiki")])
def test_a_persons_commit_may_be_under_the_repositorys_own_name(repo, own, name):
    repo.git("config", "user.name", "Zonewiki")
    repo.git("config", "user.email", "z@localhost")
    (repo.repo / "p.md").write_text("by hand")
    sha = hands.Hands(repo.wiki, repo.wiki / "log").commit(P, "by hand", False, own)
    assert repo.git("log", "-1", "--format=%H %an %cn") == f"{sha} {name} {name}"
    plans = [ops.Epoch(random.Random(n), "zqt-1") for n in range(200)]
    assert 70 < sum(plan.own for plan in plans) < 130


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


def found_in(tmp_path):
    result = {"limits": {}, "unasked": {}, "examples": {}, "findings": [], "cut_errors": [], "kept_errors": [], "harness": None}
    return epoch.Found({"epoch": 7, "known": ["O5 | none | known"]}, tmp_path, result), result


def test_what_wasnt_asked_is_told_with_its_first_example(tmp_path):
    found, result = found_in(tmp_path)
    for cut, examples in ((3, ("", "of cut 3", "its second")), (4, ("of cut 4",))):
        verdict = oracles.Verdict()
        for example in examples:
            verdict.skip("O3", "why", example)
        found.add(verdict, f"cut {cut}", lambda: None)
    assert json.loads((tmp_path / "result.json").read_text())["unasked"] == {"O3: why": 4} and result["examples"] == {"O3: why": "epoch 7, cut 3: of cut 3"}
    totals = hunt.Totals()
    for said in (result, {**result, "examples": {"O3: why": "of a later epoch"}}, {**result, "unasked": {"O3: other": 1}, "examples": {}}):
        totals.add({"cuts": 1, "kills": 0, **said})
    assert "       8 O3: why\n         one: epoch 7, cut 3: of cut 3\n" in totals.summary(60) and "later epoch" not in totals.summary(60)


def test_a_finding_stays_though_its_folder_cant_be_made(tmp_path):
    def full():
        assert len(json.loads((tmp_path / "result.json").read_text())["findings"]) == 3     # written before
        raise OSError(28, "No space left on device")

    found, result = found_in(tmp_path)
    verdict = oracles.Verdict([oracles.Finding("O5", "none", "known", ""), oracles.Finding("O1", "save", "page gone", ""), oracles.Finding("O6", "none", "x", "")])
    verdict.skip("O6", "why")
    verdict.errors.append("the harness's own")
    found.add(verdict, "cut 3", full)
    said = json.loads((tmp_path / "result.json").read_text())
    assert [f["key"] for f in said["findings"]] == ["O5 | none | known", "O1 | save | page gone", "O6 | none | x"] and said["unasked"] == {"O6: why": 1}
    assert said["cut_errors"][0] == "cut 3: the harness's own" and "No space left" in said["cut_errors"][1] and len(said["cut_errors"]) == 2
    verdict.errors.clear()
    found.add(verdict, "cut 4", lambda: "there")        # each kind not known has the folder
    assert [f["folder"] for f in result["findings"][3:]] == ["", "there", "there"]


def test_a_result_is_written_on_a_full_disk(tmp_path, monkeypatch):
    (tmp_path / epoch.RESERVE).write_text("x")
    write = type(tmp_path).write_text

    def full(self, *args, **more):
        if (tmp_path / epoch.RESERVE).exists():
            raise OSError(28, "No space left on device")
        return write(self, *args, **more)

    monkeypatch.setattr(type(tmp_path), "write_text", full)
    epoch._write(tmp_path, {"cuts": 1})
    assert json.loads((tmp_path / "result.json").read_text()) == {"cuts": 1}


def test_a_recording_that_fails_keeps_what_was_wrong_before_it(tmp_path, monkeypatch):
    (tmp_path / "base").mkdir()
    (tmp_path / "out").mkdir()

    def record(wiki, out, plan):
        plan.s = KilledSession(None)
        plan.s.marks.append({"name": "save", "run": 1, "wrong": "a page is gone"})
        raise HarnessError("the trace can't be read")

    monkeypatch.setattr(epoch, "record", record)
    epoch.run({"seed": 1, "epoch": 1, "base": str(tmp_path / "base"), "out": str(tmp_path / "out"), "cuts": 3, "known": []})
    said = json.loads((tmp_path / "out/result.json").read_text())
    assert [f["oracle"] for f in said["findings"]] == ["live"] and said["harness"] == "the trace can't be read"
    assert (tmp_path / "out/found-unread/marks.json").exists()


def test_what_wasnt_asked_and_the_time_waited_are_in_the_summary():
    totals = hunt.Totals()
    for _ in range(2):
        totals.add({**result(), "unasked": {"O6: the start didn't check": 3}})
    totals.waited, totals.went = 29.0, 60.0
    said = totals.summary(60)
    assert "never asked, of who reads what (O3): /diff" in said and "whether the name of a group's space" in said
    assert "     6 O6: the start didn't check" in said and "waited for room or memory: 29 s of 60 s" in said and totals.code() == 0
    totals.waited = 31.0
    assert totals.code() == 2


def test_a_hunt_lets_go_of_the_build_caches_lock_once_the_server_is_built(tmp_path, monkeypatch):
    lock, other = (os.open(tmp_path / name, os.O_CREAT | os.O_RDWR) for name in ("zone.lock", "other"))
    hunt.let_go_of_cache(other)
    os.close(other)                     # it was open still
    hunt.let_go_of_cache(lock)
    with pytest.raises(OSError):
        os.close(lock)
    hunt.let_go_of_cache(lock)          # nothing there
    did = []

    class Stops:
        def __init__(self, *its):
            did.append("epochs")
            raise KeyboardInterrupt

    monkeypatch.setenv("ZONE_CRASH_KEEP", str(tmp_path))
    monkeypatch.setattr(hunt, "room", lambda keep: None)
    monkeypatch.setattr(hunt, "binary", lambda: did.append("built"))
    monkeypatch.setattr(hunt, "let_go_of_cache", lambda: did.append("let go"))
    monkeypatch.setattr(hunt, "Hunt", Stops)
    with pytest.raises(KeyboardInterrupt):
        hunt.hunt(tmp_path, 1, 1.0, 1)
    assert did == ["built", "let go", "epochs"]


def test_a_hunt_counts_the_time_it_waits_for_memory(tmp_path, monkeypatch):
    monkeypatch.setattr(hunt, "available", lambda: 0)
    h = hunt.Hunt(tmp_path, 1, 1, None)
    h.go(0.5)
    assert 0.2 < h.totals.waited <= h.totals.went and h.totals.code() == 2


def test_an_epoch_that_ended_badly_is_an_error_though_it_wrote_a_result(tmp_path):
    (tmp_path / "result.json").write_text(json.dumps(result()))
    (tmp_path / "epoch.log").write_text("killed")
    proc = subprocess.Popen(["sh", "-c", "exit 137"])
    proc.wait()
    said = hunt.Hunt(tmp_path, 1, 1, None).result(hunt.Running(1, proc, tmp_path, 0), "")
    assert "ended with 137" in said["harness"] and said["cuts"] == 20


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
    # Another kind of the same cut names the same folder.
    h.keep_one(hunt.Running(2, None, tmp_path, 0), {**found, "key": "O6 | none | beside"})
    assert len(list(keep.iterdir())) == 3 and h.totals.folders["O6 | none | beside"][0] in map(str, keep.iterdir())
    monkeypatch.setattr(hunt, "KEEP_MAX", 350)
    h.keep_one(hunt.Running(9, None, tmp_path, 0), {**found, "key": "O5 | none | other", "folder": str(there) + "/"})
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


def test_the_locks_a_start_speaks_of_are_those_of_the_stores(tmp_path):
    """A repository in its making goes as a whole."""
    for name in ("dev/.git/logs/HEAD.lock", "main/.git/HEAD.lock", "~/bob/home/.git/refs/heads/main.lock", ".zone/tmp/store-12/.git/HEAD.lock", ".zone/tmp/store-12/repo/.git/index.lock"):
        (tmp_path / name).parent.mkdir(parents=True)
        (tmp_path / name).touch()
    assert {str(path.relative_to(tmp_path)) for path in locks(tmp_path)} == {"main/.git/HEAD.lock", "~/bob/home/.git/refs/heads/main.lock", "dev/.git/logs/HEAD.lock"}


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
    assert open(source).read() != open(changed).read() and {oracle for oracle, _ in plant.finds} <= oracles.SPEC.keys()
    with pytest.raises(HarnessError, match="0 times"):
        plants.overlay(plants.Plant("", plant.file, "not in this file", "", ()), tmp_path)


def test_a_plant_is_caught_by_its_own_finding_alone():
    p4, p5, p8 = (plants.PLANTS[name] for name in ("P4", "P5", "P8"))
    torn = "the pack .git/objects/pack/pack-N or its index isn't whole (<nil>)"
    for how in ("history broken", "a whole history left as broken"):
        assert [name for name, p in plants.PLANTS.items() if p.names(f"O5 | none | {how}: {torn}")] == ["P8"]
    assert not p8.names("O5 | none | history broken: the log doesn't say")
    p9 = plants.PLANTS["P9"]
    assert [p9.names(f"O3 | none | {who} reads again: {what}") for who in ("a removed member", "one who was never a member", "one whose private space it isn't")
            for what in ("a history is cloned", "a page")] == [False, False, True, False, True, False]
    assert p5.names("O6 | autosave | noted file uncommitted") and not p5.names("O6 | save | page uncommitted")      # as an unchanged server had it once
    assert p4.names("O5 | none | history broken: the log doesn't say")
    for main in ("history broken: the branch's log ends at N, which isn't Zonewiki's", "a whole commit given up", "old commits gone"):
        assert not any(p.names(f"O5 | none | {main}") for p in plants.PLANTS.values())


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
